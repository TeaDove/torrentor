package torrentorservice

import (
	"context"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

const metadataTimeout = 10 * time.Second

func (r *Service) DownloadAndSaveFromMagnet(ctx context.Context, magnetLink string) (*dto.TorrentEntity, error) {
	spec, err := torrent.TorrentSpecFromMagnetUri(magnetLink)
	if err != nil {
		return nil, errors.Wrap(err, "parse magnet")
	}

	infoHash := torrentsupplier.SpecInfoHash(spec)

	release, err := r.beginTorrentOperation(ctx, infoHash)
	if err != nil {
		return nil, errors.Wrap(err, "start magnet download")
	}

	defer release()

	err = r.checkNotDeleting(infoHash)
	if err != nil {
		return nil, errors.Wrap(err, "start magnet download")
	}

	metadataCtx, cancel := r.newMetadataContext(ctx)
	defer cancel()

	torrentObj, err := r.torrentSupplier.AddTorrentAndWait(metadataCtx, spec)
	if err != nil {
		return nil, errors.Wrap(err, "resolve magnet")
	}

	entity, err := r.registerResolvedTorrent(ctx, infoHash, torrentObj)
	if err != nil {
		return nil, errors.Wrap(err, "register magnet download")
	}

	zerolog.Ctx(ctx).Info().Object("torrent", entity).Msg("torrent.saved")

	return entity, nil
}

func (r *Service) registerResolvedTorrent(
	ctx context.Context,
	originalHash metainfo.Hash,
	torrentObj *torrent.Torrent,
) (*dto.TorrentEntity, error) {
	infoHash := torrentObj.InfoHash()
	if infoHash != originalHash {
		release, err := r.beginTorrentOperation(ctx, infoHash)
		if err != nil {
			return nil, errors.Wrap(err, "lock resolved torrent")
		}

		defer release()
	}

	select {
	case <-torrentObj.Closed():
		return nil, errors.New("resolved torrent is closed")
	default:
	}

	err := r.checkNotDeleting(infoHash)
	if err != nil {
		torrentObj.Drop()

		return nil, errors.Wrap(err, "register torrent")
	}

	entity, ok := r.GetTorrentByInfoHash(infoHash)
	if ok {
		return entity, nil
	}

	metadata := torrentObj.Metainfo()

	err = r.storeMetadata(ctx, infoHash, metadata)
	if err != nil {
		torrentObj.Drop()

		return nil, errors.Wrap(err, "save torrent metadata")
	}

	entity, err = r.startTorrent(torrentObj, time.Unix(metadata.CreationDate, 0).UTC())
	if err != nil {
		torrentObj.Drop()

		return nil, errors.Wrap(err, "start torrent")
	}

	return entity, nil
}

func (r *Service) startTorrent(
	torrentObj *torrent.Torrent, createdAt time.Time,
) (*dto.TorrentEntity, error) {
	entity, err := r.makeTorrentMeta(torrentObj)
	if err != nil {
		return nil, errors.Wrap(err, "create torrent entity")
	}

	entity.CreatedAt = createdAt

	monitorContext, stop := context.WithCancel(r.monitorContext)
	done := make(chan struct{})

	download := &activeDownload{entity: entity, stop: stop, done: done}

	r.hashToTorrentMu.Lock()
	control := r.controls.Torrents[entity.InfoHash.String()]
	download.applyDownloadControl(r.controls.Paused, control)
	download.applyUploadControl(r.controls.SeedingPaused, control)
	r.hashToTorrent[entity.InfoHash] = download
	snapshot := snapshotTorrent(entity)
	r.hashToTorrentMu.Unlock()

	r.monitors.Go(func() {
		defer close(done)
		defer stop()

		r.monitorTorrent(monitorContext, entity)
	})

	return snapshot, nil
}

type ServiceStats struct {
	Storage          ServiceStorage   `json:"storage"`
	Preparation      dto.PrepareStats `json:"preparation"`
	StartedAt        time.Time        `json:"startedAt"`
	TorrentsCount    int              `json:"torrentsCount"`
	FilesCount       int              `json:"filesCount"`
	TotalSize        string           `json:"totalSize"`
	OriginalSize     string           `json:"originalSize"`
	PreparedSize     string           `json:"preparedSize"`
	FreeSize         string           `json:"freeSize,omitempty"`
	DownloadsPaused  bool             `json:"downloadsPaused"`
	UploadsPaused    bool             `json:"uploadsPaused"`
	DownloadingCount int              `json:"downloadingCount"`
	SeedingCount     int              `json:"seedingCount"`
	DownloadRate     float64          `json:"downloadRate"`
	UploadRate       float64          `json:"uploadRate"`
}

type ServiceStorage struct {
	Original        convutils.Byte  `json:"original"`
	Prepared        convutils.Byte  `json:"prepared"`
	PreparedPending bool            `json:"preparedPending,omitempty"`
	Available       *convutils.Byte `json:"available,omitempty"`
}

func (r *Service) makeTorrentStats() ServiceStats {
	usage := r.storageUsage()

	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	stats := ServiceStats{
		Preparation:     r.prepareStatsLocked(nil),
		StartedAt:       r.startedAt,
		TorrentsCount:   len(r.hashToTorrent),
		DownloadsPaused: r.controls.Paused,
		UploadsPaused:   r.controls.SeedingPaused,
		DownloadRate:    r.traffic.downloadRate,
		UploadRate:      r.traffic.uploadRate,
	}

	var size convutils.Byte

	for _, download := range r.hashToTorrent {
		entity := download.entity
		if entity.Completed {
			size += entity.Size
		} else {
			size += convutils.Byte(max(0, entity.Progress.BytesDownloaded))
		}

		stats.FilesCount += len(entity.FilePathMap)

		switch {
		case download.removing:
		case entity.Completed && !entity.UploadPaused:
			stats.SeedingCount++
		case !entity.Completed && !entity.DownloadPaused:
			stats.DownloadingCount++
		}
	}

	stats.OriginalSize = size.String()
	stats.PreparedSize = usage.bytes.String()
	stats.TotalSize = (size + usage.bytes).String()
	stats.Storage = ServiceStorage{
		Original: size, Prepared: usage.bytes, Available: usage.freeSize, PreparedPending: usage.measuredAt.IsZero(),
	}

	if usage.freeSize != nil {
		stats.FreeSize = usage.freeSize.String()
	}

	return stats
}

func (r *Service) StatsChan(ctx context.Context) (ServiceStats, <-chan torrent.ClientStats) {
	return r.makeTorrentStats(), r.torrentSupplier.StatsChan(ctx, time.Minute)
}

func (r *Service) Stats() (ServiceStats, torrent.ClientStats) {
	return r.makeTorrentStats(), r.torrentSupplier.Stats()
}
