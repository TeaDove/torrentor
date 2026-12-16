package torrentorservice

import (
	"context"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"

	"github.com/teadove/torrentor/internal/dto"
)

const metadataTimeout = 10 * time.Second

func (r *Service) DownloadAndSaveFromMagnet(ctx context.Context, magnetLink string) (*dto.TorrentEntity, error) {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	err := r.monitorContext.Err()
	if err != nil {
		return nil, errors.Wrap(err, "torrent service stopped")
	}

	metadataCtx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	torrentObj, err := r.torrentSupplier.AddMagnetAndWait(metadataCtx, magnetLink)
	if err != nil {
		return nil, errors.Wrap(err, "resolve magnet")
	}

	entity, ok := r.GetTorrentByInfoHash(torrentObj.InfoHash())
	if ok {
		if entity.Obj != torrentObj {
			torrentObj.Drop()

			return nil, errors.New("torrent deletion is incomplete")
		}

		return entity, nil
	}

	metadata := torrentObj.Metainfo()

	err = r.storeMetadata(ctx, torrentObj.InfoHash(), metadata)
	if err != nil {
		torrentObj.Drop()

		return nil, errors.Wrap(err, "save torrent metadata")
	}

	entity, err = r.startTorrent(torrentObj, time.Unix(metadata.CreationDate, 0).UTC())
	if err != nil {
		torrentObj.Drop()

		return nil, errors.Wrap(err, "start torrent")
	}

	zerolog.Ctx(ctx).Info().Object("torrent", entity).Msg("torrent.saved")

	return entity, nil
}

func (r *Service) startTorrent(torrentObj *torrent.Torrent, createdAt time.Time) (*dto.TorrentEntity, error) {
	entity, err := r.makeTorrentMeta(torrentObj)
	if err != nil {
		return nil, errors.Wrap(err, "create torrent entity")
	}

	entity.CreatedAt = createdAt

	torrentObj.DownloadAll()

	monitorContext, stop := context.WithCancel(r.monitorContext)
	done := make(chan struct{})

	snapshot := snapshotTorrent(entity)

	r.hashToTorrentMu.Lock()
	r.hashToTorrent[entity.InfoHash] = &activeDownload{entity: entity, stop: stop, done: done}
	r.hashToTorrentMu.Unlock()

	r.monitors.Go(func() {
		defer close(done)
		defer stop()

		r.monitorTorrent(monitorContext, entity)
	})

	return snapshot, nil
}

type ServiceStats struct {
	StartedAt     time.Time `json:"startedAt"`
	TorrentsCount int       `json:"torrentsCount"`
	FilesCount    int       `json:"filesCount"`
	TotalSize     string    `json:"totalSize"`
}

func (r *Service) makeTorrentStats() ServiceStats {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	stats := ServiceStats{
		StartedAt:     r.startedAt,
		TorrentsCount: len(r.hashToTorrent),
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
