package torrentorservice

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

type activeDownload struct {
	entity *dto.TorrentEntity
	stop   func()
	done   <-chan struct{}

	playback      map[string]*playbackJob
	playbackPlans map[string]map[string]PlaybackState
	playbackRates map[string]float64
	archives      int
	removing      bool
	prioritizing  bool
	sampledAt     time.Time
}

func (r *Service) GetTorrentByInfoHash(infoHash metainfo.Hash) (*dto.TorrentEntity, bool) {
	return r.torrentSnapshot(infoHash, false)
}

func (r *Service) GetTorrentDetails(infoHash metainfo.Hash) (*dto.TorrentEntity, bool) {
	return r.torrentSnapshot(infoHash, true)
}

func (r *Service) torrentSnapshot(infoHash metainfo.Hash, includePreparation bool) (*dto.TorrentEntity, bool) {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	download, ok := r.hashToTorrent[infoHash]
	if !ok {
		return nil, false
	}

	snapshot := snapshotTorrent(download.entity)
	snapshot.Prepare = r.controls.Torrents[infoHash.String()].Prepare

	if includePreparation {
		snapshot.Preparation = r.prepareStatsLocked(download)
	}

	if len(download.playback) > 0 {
		for _, file := range snapshot.FileHashMap {
			annotatePreparation(download, file)
		}
	}

	return snapshot, true
}

func (r *Service) ListOpenTorrents() []*dto.TorrentEntity {
	r.hashToTorrentMu.RLock()
	torrents := make([]*dto.TorrentEntity, 0, len(r.hashToTorrent))

	for _, download := range r.hashToTorrent {
		torrents = append(torrents, snapshotTorrent(download.entity))
	}

	r.hashToTorrentMu.RUnlock()

	slices.SortFunc(torrents, func(first, second *dto.TorrentEntity) int {
		return bytes.Compare(first.InfoHash[:], second.InfoHash[:])
	})

	return torrents
}

func snapshotTorrent(entity *dto.TorrentEntity) *dto.TorrentEntity {
	snapshot := *entity
	snapshot.FilePathMap = make(map[string]*dto.FileEntity, len(entity.FilePathMap))
	snapshot.FileHashMap = make(map[string]*dto.FileEntity, len(entity.FileHashMap))

	for path, file := range entity.FilePathMap {
		fileSnapshot := *file
		fileSnapshot.Torrent = &snapshot
		snapshot.FilePathMap[path] = &fileSnapshot
		snapshot.FileHashMap[file.PathHash] = &fileSnapshot
	}

	return &snapshot
}

func (r *Service) DeleteTorrentByInfoHash(ctx context.Context, infoHash metainfo.Hash) (bool, error) {
	release, err := r.beginTorrentOperation(ctx, infoHash)
	if err != nil {
		return false, errors.Wrap(err, "start torrent deletion")
	}

	defer release()

	pending, err := r.deletionPending(infoHash)
	if err != nil {
		return false, errors.Wrap(err, "check torrent deletion")
	}

	r.hashToTorrentMu.RLock()
	download, exists := r.hashToTorrent[infoHash]
	archiveInUse := exists && download.archives > 0
	r.hashToTorrentMu.RUnlock()

	if archiveInUse {
		return false, ErrArchiveInUse
	}

	if !pending && !exists {
		return false, nil
	}

	err = os.Mkdir(r.deletionPath(infoHash), 0o700)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return false, errors.Wrap(err, "record torrent deletion")
	}

	err = r.finishDeletion(ctx, infoHash)
	if err != nil {
		return false, errors.Wrap(err, "finish torrent deletion")
	}

	return true, nil
}

func (r *Service) activeTorrent(infoHash metainfo.Hash) *activeDownload {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	return r.hashToTorrent[infoHash]
}

func (r *Service) finishDeletion(ctx context.Context, infoHash metainfo.Hash) error {
	r.hashToTorrentMu.Lock()
	download := r.hashToTorrent[infoHash]

	if download != nil {
		download.removing = true
		download.stop()

		for _, job := range download.playback {
			job.cancel()
		}
	}
	r.hashToTorrentMu.Unlock()

	if download != nil {
		<-download.done

		for _, job := range download.playback {
			<-job.done
		}

		download.entity.Obj.Drop()
	}

	err := r.removeTorrentData(infoHash)
	if err != nil {
		return errors.Wrap(err, "remove torrent data")
	}

	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	_, hasControl := r.controls.Torrents[infoHash.String()]
	if hasControl {
		err = r.saveTorrentControl(ctx, infoHash, torrentControl{})
		if err != nil {
			return errors.Wrap(err, "clear deleted torrent control")
		}
	}

	err = os.Remove(r.deletionPath(infoHash))
	if err != nil {
		return errors.Wrap(err, "clear torrent deletion record")
	}

	delete(r.hashToTorrent, infoHash)

	return nil
}

func (r *Service) removeTorrentData(infoHash metainfo.Hash) error {
	err := os.RemoveAll(filepath.Join(r.torrentDataDir, infoHash.String()))
	if err != nil {
		return errors.Wrap(err, "remove torrent payload")
	}

	err = os.RemoveAll(filepath.Join(r.unpackDataDir, infoHash.String()))
	if err != nil {
		return errors.Wrap(err, "remove unpacked files")
	}

	r.invalidatePreparedSize()

	err = os.Remove(r.metadataPath(infoHash))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "remove torrent metadata")
	}

	return nil
}

func (r *Service) WatchableFiles() map[string]map[string]bool {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	files := make(map[string]map[string]bool, len(r.hashToTorrent))

	for hash, download := range r.hashToTorrent {
		if download.removing {
			continue
		}

		watchable := make(map[string]bool)

		for pathHash, file := range download.entity.FileHashMap {
			if file.Completed && file.IsVideo() {
				watchable[pathHash] = true
			}
		}

		files[hash.String()] = watchable
	}

	return files
}
