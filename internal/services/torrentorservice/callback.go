package torrentorservice

import (
	"context"
	"strings"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
)

const completionCheckPeriod = 2 * time.Second

func (r *Service) monitorTorrent(ctx context.Context, entity *dto.TorrentEntity) {
	pending := entity.FlatFiles()
	if len(pending) == 0 {
		return
	}

	ticker := time.NewTicker(completionCheckPeriod)
	defer ticker.Stop()

	for {
		pending = r.markReadyFiles(ctx, pending)
		if len(pending) == 0 {
			break
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}

	select {
	case <-ctx.Done():
	case <-entity.Obj.Complete().On():
		r.hashToTorrentMu.Lock()
		entity.Completed = true
		r.hashToTorrentMu.Unlock()

		zerolog.Ctx(ctx).Info().Object("torrent", entity).Msg("torrent.download.completed")
	}
}

func (r *Service) markReadyFiles(
	ctx context.Context,
	pending []*dto.FileEntity,
) []*dto.FileEntity {
	notReady := pending[:0]

	for _, file := range pending {
		if ctx.Err() != nil {
			return pending
		}

		if !fileVerified(file.Obj) {
			notReady = append(notReady, file)

			continue
		}

		r.markFileReady(ctx, file)
	}

	return notReady
}

func fileVerified(file *torrent.File) bool {
	if file.BytesCompleted() != file.Length() {
		return false
	}

	for _, state := range file.State() {
		if !state.Ok || !state.Complete {
			return false
		}
	}

	return true
}

func (r *Service) markFileReady(ctx context.Context, file *dto.FileEntity) {
	var metadata dto.Metadata

	if file.IsVideo() || strings.HasPrefix(file.Mimetype, "audio/") {
		mediaMetadata, err := r.ffmpegService.ExportMetadata(ctx, file.Location())
		if err != nil {
			zerolog.Ctx(ctx).Warn().Err(err).Object("file", file).Msg("torrent.file.metadata.failed")
		} else {
			metadata = mediaMetadata
		}
	}

	r.hashToTorrentMu.Lock()
	file.Meta = metadata
	file.Completed = true
	r.hashToTorrentMu.Unlock()

	if file.PlaybackFormat() == "" {
		return
	}

	err := r.ensurePlayback(ctx, file, false)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrDownloadNotFound) {
		zerolog.Ctx(ctx).Error().Err(err).Object("file", file).Msg("playback.queue.failed")
	}
}
