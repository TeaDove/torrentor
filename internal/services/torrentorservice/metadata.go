package torrentorservice

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
)

const (
	torrentFileSuffix = ".torrent"
	deletionSuffix    = ".deleting"
)

func (r *Service) metadataPath(infoHash metainfo.Hash) string {
	return filepath.Join(r.metadataDir, infoHash.String()+torrentFileSuffix)
}

func (r *Service) storeMetadata(ctx context.Context, infoHash metainfo.Hash, metadata metainfo.MetaInfo) error {
	err := writeMetadataFile(ctx, r.metadataPath(infoHash), metadata.Write)

	return errors.Wrap(err, "store torrent metadata")
}

func writeMetadataFile(ctx context.Context, path string, write func(io.Writer) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".pending-")
	if err != nil {
		return errors.Wrap(err, "create metadata file")
	}

	defer removeMetadataTempFile(ctx, file.Name())

	writeErr := write(file)
	closeErr := file.Close()

	err = errors.Join(writeErr, closeErr)
	if err != nil {
		return errors.Wrap(err, "write metadata")
	}

	err = os.Rename(file.Name(), path)
	if err != nil {
		return errors.Wrap(err, "publish metadata")
	}

	return nil
}

func removeMetadataTempFile(ctx context.Context, filePath string) {
	err := os.Remove(filePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("torrent.metadata.cleanup.failed")
	}
}

func (r *Service) deletionPath(infoHash metainfo.Hash) string {
	return filepath.Join(r.metadataDir, infoHash.String()+deletionSuffix)
}

func (r *Service) deletionPending(infoHash metainfo.Hash) (bool, error) {
	_, err := os.Lstat(r.deletionPath(infoHash))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	return err == nil, errors.Wrap(err, "inspect torrent deletion record")
}

func (r *Service) checkNotDeleting(infoHash metainfo.Hash) error {
	pending, err := r.deletionPending(infoHash)
	if err != nil {
		return errors.Wrap(err, "check torrent deletion")
	}

	if pending {
		return errors.New("torrent deletion is incomplete")
	}

	return nil
}
