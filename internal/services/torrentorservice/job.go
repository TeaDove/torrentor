package torrentorservice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
)

func (r *Service) restartDownloadForAllTorrents(ctx context.Context) error {
	hashes, err := r.savedTorrentHashes(ctx)
	if err != nil {
		return errors.Wrap(err, "list saved torrents")
	}

	for hash := range hashes {
		if ctx.Err() != nil {
			return errors.Wrap(ctx.Err(), "restore torrents")
		}

		err = r.restoreTorrent(ctx, hash)
		if err != nil {
			zerolog.Ctx(ctx).Warn().Err(err).Stringer("infoHash", hash).Msg("torrent.restore.failed")
		}
	}

	return nil
}

func (r *Service) savedTorrentHashes(ctx context.Context) (map[metainfo.Hash]struct{}, error) {
	records, err := os.ReadDir(r.metadataDir)
	if err != nil {
		return nil, errors.Wrap(err, "list saved metadata")
	}

	torrentDirectories, err := os.ReadDir(r.torrentDataDir)
	if err != nil {
		return nil, errors.Wrap(err, "list torrent directories")
	}

	hashes := make(map[metainfo.Hash]struct{}, len(records)+len(torrentDirectories))

	for _, record := range records {
		if !record.IsDir() && strings.HasSuffix(record.Name(), torrentFileSuffix) {
			addSavedHash(ctx, hashes, strings.TrimSuffix(record.Name(), torrentFileSuffix))
		}
	}

	for _, record := range torrentDirectories {
		if record.IsDir() && !strings.HasPrefix(record.Name(), ".") {
			addSavedHash(ctx, hashes, record.Name())
		}
	}

	return hashes, nil
}

func addSavedHash(ctx context.Context, hashes map[metainfo.Hash]struct{}, value string) {
	var hash metainfo.Hash

	err := hash.FromHexString(value)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("torrent.restore.invalid.hash")

		return
	}

	hashes[hash] = struct{}{}
}

func (r *Service) restoreTorrent(ctx context.Context, infoHash metainfo.Hash) error {
	r.lifecycleMu.Lock()
	defer r.lifecycleMu.Unlock()

	r.hashToTorrentMu.RLock()
	_, exists := r.hashToTorrent[infoHash]
	r.hashToTorrentMu.RUnlock()

	if exists {
		return nil
	}

	if ctx.Err() != nil {
		return errors.Wrap(ctx.Err(), "restore torrent")
	}

	metadata, err := metainfo.LoadFromFile(r.metadataPath(infoHash))
	if errors.Is(err, os.ErrNotExist) {
		return r.restoreLegacyTorrent(ctx, infoHash)
	}

	if err != nil {
		return errors.Wrap(err, "load metadata")
	}

	torrentObj, err := r.torrentSupplier.AddSavedTorrent(infoHash, metadata)
	if err != nil {
		return errors.Wrap(err, "add saved torrent")
	}

	_, err = r.startTorrent(torrentObj, time.Unix(metadata.CreationDate, 0).UTC())
	if err != nil {
		torrentObj.Drop()

		return errors.Wrap(err, "start saved torrent")
	}

	return nil
}

func (r *Service) restoreLegacyTorrent(ctx context.Context, infoHash metainfo.Hash) error {
	_, err := os.Stat(filepath.Join(r.torrentDataDir, infoHash.String()))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return errors.Wrap(err, "inspect legacy torrent directory")
	}

	metadataCtx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	torrentObj, err := r.torrentSupplier.GetTorrentByInfoHash(metadataCtx, infoHash)
	if err != nil {
		return errors.Wrap(err, "resolve legacy torrent metadata")
	}

	metadata := torrentObj.Metainfo()

	err = r.storeMetadata(ctx, infoHash, metadata)
	if err != nil {
		torrentObj.Drop()

		return errors.Wrap(err, "save legacy torrent metadata")
	}

	_, err = r.startTorrent(torrentObj, time.Unix(metadata.CreationDate, 0).UTC())
	if err != nil {
		torrentObj.Drop()

		return errors.Wrap(err, "start legacy torrent")
	}

	return nil
}
