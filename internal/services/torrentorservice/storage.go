package torrentorservice

import (
	"bytes"
	"os"
	"slices"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

type activeDownload struct {
	entity *dto.TorrentEntity
	stop   func()
	done   <-chan struct{}
}

func (r *Service) GetTorrentByInfoHash(infoHash metainfo.Hash) (*dto.TorrentEntity, bool) {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	download, ok := r.hashToTorrent[infoHash]
	if !ok {
		return nil, false
	}

	return snapshotTorrent(download.entity), true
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

func (r *Service) DeleteTorrentByInfoHash(infoHash metainfo.Hash) (bool, error) {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	r.hashToTorrentMu.RLock()
	download, ok := r.hashToTorrent[infoHash]
	r.hashToTorrentMu.RUnlock()

	if !ok {
		return false, nil
	}

	download.stop()
	<-download.done

	download.entity.Obj.Drop()

	err := r.removeTorrentData(download.entity)
	if err != nil {
		return false, errors.Wrap(err, "remove torrent data")
	}

	r.hashToTorrentMu.Lock()
	delete(r.hashToTorrent, infoHash)
	r.hashToTorrentMu.Unlock()

	return true, nil
}

func (r *Service) removeTorrentData(entity *dto.TorrentEntity) error {
	err := os.RemoveAll(entity.RootLocation())
	if err != nil {
		return errors.Wrap(err, "remove torrent payload")
	}

	err = os.RemoveAll(entity.UnpackLocation())
	if err != nil {
		return errors.Wrap(err, "remove unpacked files")
	}

	err = os.Remove(r.metadataPath(entity.InfoHash))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "remove torrent metadata")
	}

	return nil
}
