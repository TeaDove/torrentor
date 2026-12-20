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

	for _, hash := range hashes {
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

func (r *Service) savedTorrentHashes(ctx context.Context) ([]metainfo.Hash, error) {
	records, err := os.ReadDir(r.metadataDir)
	if err != nil {
		return nil, errors.Wrap(err, "list saved metadata")
	}

	torrentDirectories, err := os.ReadDir(r.torrentDataDir)
	if err != nil {
		return nil, errors.Wrap(err, "list torrent directories")
	}

	seen := make(map[metainfo.Hash]struct{}, len(records)+len(torrentDirectories))
	hashes := make([]metainfo.Hash, 0, len(records)+len(torrentDirectories))

	for _, record := range records {
		suffix := torrentFileSuffix
		if record.IsDir() {
			suffix = deletionSuffix
		}

		hashString, ok := strings.CutSuffix(record.Name(), suffix)
		if ok {
			hashes = appendSavedHash(ctx, hashes, seen, hashString)
		}
	}

	for _, record := range torrentDirectories {
		if record.IsDir() && !strings.HasPrefix(record.Name(), ".") {
			hashes = appendSavedHash(ctx, hashes, seen, record.Name())
		}
	}

	return hashes, nil
}

func appendSavedHash(
	ctx context.Context,
	hashes []metainfo.Hash,
	seen map[metainfo.Hash]struct{},
	value string,
) []metainfo.Hash {
	var hash metainfo.Hash

	err := hash.FromHexString(value)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("torrent.restore.invalid.hash")

		return hashes
	}

	_, exists := seen[hash]
	if exists {
		return hashes
	}

	seen[hash] = struct{}{}

	return append(hashes, hash)
}

func (r *Service) restoreTorrent(ctx context.Context, infoHash metainfo.Hash) error {
	release, err := r.beginTorrentOperation(ctx, infoHash)
	if err != nil {
		return errors.Wrap(err, "restore torrent")
	}

	defer release()

	pending, err := r.deletionPending(infoHash)
	if err != nil {
		return errors.Wrap(err, "check pending deletion")
	}

	if pending {
		return errors.Wrap(r.finishDeletion(ctx, infoHash), "retry pending deletion")
	}

	if r.activeTorrent(infoHash) != nil {
		return nil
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

	_, err = r.startTorrent(torrentObj, time.Unix(metadata.CreationDate, 0).UTC(), false)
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

	metadataCtx, cancel := r.newMetadataContext(ctx)
	defer cancel()

	torrentObj, err := r.torrentSupplier.GetTorrentByInfoHash(metadataCtx, infoHash)
	if err != nil {
		return errors.Wrap(err, "resolve legacy torrent metadata")
	}

	_, err = r.registerResolvedTorrent(ctx, infoHash, torrentObj)

	return errors.Wrap(err, "resume legacy torrent")
}
