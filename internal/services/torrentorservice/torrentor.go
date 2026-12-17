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

func (r *Service) startTorrent(torrentObj *torrent.Torrent, createdAt time.Time) (*dto.TorrentEntity, error) {
	entity, err := r.makeTorrentMeta(torrentObj)
	if err != nil {
		return nil, errors.Wrap(err, "create torrent entity")
	}

	entity.CreatedAt = createdAt

	monitorContext, stop := context.WithCancel(r.monitorContext)
	done := make(chan struct{})

	download := &activeDownload{entity: entity, stop: stop, done: done}

	r.hashToTorrentMu.Lock()
	download.applyControl(r.controls.Paused, r.controls.Torrents[entity.InfoHash.String()])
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
	StartedAt       time.Time `json:"startedAt"`
	TorrentsCount   int       `json:"torrentsCount"`
	FilesCount      int       `json:"filesCount"`
	TotalSize       string    `json:"totalSize"`
	DownloadsPaused bool      `json:"downloadsPaused"`
}

func (r *Service) makeTorrentStats() ServiceStats {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	stats := ServiceStats{
		StartedAt:       r.startedAt,
		TorrentsCount:   len(r.hashToTorrent),
		DownloadsPaused: r.controls.Paused,
	}

	var size convutils.Byte

	for _, download := range r.hashToTorrent {
		size += download.entity.Size
		stats.FilesCount += len(download.entity.FilePathMap)
	}

	stats.TotalSize = size.String()

	return stats
}

func (r *Service) StatsChan(ctx context.Context) (ServiceStats, <-chan torrent.ClientStats) {
	return r.makeTorrentStats(), r.torrentSupplier.StatsChan(ctx, time.Minute)
}

func (r *Service) Stats() (ServiceStats, torrent.ClientStats) {
	return r.makeTorrentStats(), r.torrentSupplier.Stats()
}
