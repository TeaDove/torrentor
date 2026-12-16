package torrentorservice

import (
	"context"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
)

func (r *Service) onTorrentComplete(ctx context.Context, torrentEnt *dto.TorrentEntity) {
	<-torrentEnt.Obj.Complete().On()

	torrentEnt.Completed = true

	zerolog.Ctx(ctx).
		Info().
		Object("torrent", torrentEnt).
		Msg("torrent.download.completed")
}

func (r *Service) onFileCompleteCallback(
	ctx context.Context,
	fileEnt *dto.FileEntity,
	unpack bool,
) error {
	if unpack {
		err := r.UnpackIfNeeded(ctx, fileEnt)
		if err != nil {
			return errors.Wrap(err, "failed to unpack")
		}
	}

	fileEnt.Completed = true

	zerolog.Ctx(ctx).
		Debug().
		Object("file", fileEnt).
		Msg("file.ready")

	return nil
}

func (r *Service) onFileComplete(
	ctx context.Context,
	torrentEnt *dto.TorrentEntity,
	completedCheckPeriod time.Duration,
) error {
	allFiles := torrentEnt.FlatFiles()
	if len(allFiles) == 0 {
		panic("torrent has no files")
	}

	firstFilePath := allFiles[0].Obj.Path()

	incompleteFiles := map[string]*torrent.File{}
	for _, file := range torrentEnt.Obj.Files() {
		incompleteFiles[file.Path()] = file
	}

	completedFilePaths := make([]string, 0, len(incompleteFiles))

	for {
		for _, file := range incompleteFiles {
			if file.Length() == file.BytesCompleted() {
				completedFilePaths = append(completedFilePaths, file.Path())
			}
		}

		for _, filePath := range completedFilePaths {
			unpack := false
			if filePath == firstFilePath {
				unpack = true
			}

			err := r.onFileCompleteCallback(
				ctx,
				torrentEnt.FilePathMap[dto.TrimFirstDir(filePath)],
				unpack,
			)
			if err != nil {
				return errors.Wrap(err, "failed to unpack matroska")
			}

			delete(incompleteFiles, filePath)
		}

		completedFilePaths = make([]string, 0, len(incompleteFiles))

		if len(incompleteFiles) == 0 {
			break
		}

		time.Sleep(completedCheckPeriod)
	}

	r.onTorrentComplete(ctx, torrentEnt)

	return nil
}
