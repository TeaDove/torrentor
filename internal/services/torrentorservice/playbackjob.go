package torrentorservice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
)

var ErrInvalidPlaybackProfile = errors.New("invalid playback profile")

func playbackProfiles() [4]string {
	return [4]string{"", VideoSaver, VideoReduced, AudioMono}
}

func wantsPlayback(options dto.PrepareOptions, variant string) bool {
	switch variant {
	case "":
		return options != (dto.PrepareOptions{})
	case VideoSaver:
		return options.Saver
	case VideoReduced:
		return options.Reduced
	default:
		return options.Mono
	}
}

func validProfile(variant string) bool {
	return variant == VideoReduced || variant == VideoSaver || variant == AudioMono
}

func (r *Service) reconcilePlaybackLocked(download *activeDownload, file *dto.FileEntity) {
	if !file.IsVideo() || !file.Completed || download.removing {
		return
	}

	options := r.controls.Torrents[file.Torrent.InfoHash.String()].Prepare
	if cancelDisabledProfiles(download, file, options) || options == (dto.PrepareOptions{}) {
		return
	}

	for _, variant := range playbackProfiles() {
		if !wantsPlayback(options, variant) {
			continue
		}

		if !r.profileNeedsPreparation(download, file, variant) {
			continue
		}

		r.queuePlaybackLocked(download, file, variant)

		return
	}
}

func cancelDisabledProfiles(download *activeDownload, file *dto.FileEntity, options dto.PrepareOptions) bool {
	var active bool

	for _, variant := range playbackProfiles() {
		key := playbackKey(file, variant)
		job := download.playback[key]

		if job == nil {
			continue
		}

		if !wantsPlayback(options, variant) {
			if job.failed {
				delete(download.playback, key)
			} else {
				job.cancel()
			}
		}

		active = active || !job.failed
	}

	return active
}

func (r *Service) profileNeedsPreparation(download *activeDownload, file *dto.FileEntity, variant string) bool {
	filename := filepath.Join(playbackDirectory(file), variant, variantManifest)

	if variant == "" {
		filename = filepath.Join(playbackDirectory(file), playbackManifest)
	}

	if download.playback[playbackKey(file, variant)] != nil {
		return false
	}

	_, err := os.Stat(filename)
	if !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			zerolog.Ctx(r.monitorContext).Warn().Err(err).Str("profile", variant).Msg("playback.inspect.failed")
		}

		return false
	}

	if variant == "" {
		return true
	}

	media, err := readPlaybackMedia(file)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			zerolog.Ctx(r.monitorContext).Warn().Err(err).Msg("playback.load.failed")
		}

		return false
	}

	return variant != AudioMono || len(media.Audio) > 0
}

func playbackKey(file *dto.FileEntity, variant string) string {
	return file.PathHash + "/" + variant
}

func (r *Service) queuePlaybackLocked(download *activeDownload, file *dto.FileEntity, variant string) {
	if r.monitorContext.Err() != nil {
		return
	}

	if download.playback == nil {
		download.playback = make(map[string]*playbackJob)
	}

	jobContext, cancel := context.WithCancel(r.monitorContext)
	job := &playbackJob{cancel: cancel, done: make(chan struct{})}
	download.playback[playbackKey(file, variant)] = job

	r.pendingOps.Go(func() { r.runPlaybackJob(jobContext, download, file, variant, job) })
}

func (r *Service) runPlaybackJob(
	ctx context.Context, download *activeDownload, file *dto.FileEntity, variant string, job *playbackJob,
) {
	defer job.cancel()
	defer close(job.done)

	err := r.preparePlayback(ctx, file, variant, job)
	if err != nil && !errors.Is(err, context.Canceled) {
		zerolog.Ctx(ctx).Error().Err(err).Object("file", file).Str("profile", variant).Msg("playback.prepare.failed")
	}

	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	if download.removing {
		return
	}

	if err != nil && ctx.Err() == nil {
		job.failed = true
	} else {
		delete(download.playback, playbackKey(file, variant))
	}

	r.reconcilePlaybackLocked(download, file)
}

func (r *Service) preparePlayback(ctx context.Context, file *dto.FileEntity, variant string, job *playbackJob) error {
	select {
	case r.playbackSlot <- struct{}{}:
		defer func() { <-r.playbackSlot }()
	case <-ctx.Done():
		return errors.Wrap(ctx.Err(), "wait for playback worker")
	}

	err := ctx.Err()
	if err != nil {
		return errors.Wrap(err, "start playback worker")
	}

	startedAt := time.Now()

	r.hashToTorrentMu.Lock()
	job.startedAt = startedAt
	r.hashToTorrentMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, playbackTimeout)
	defer cancel()

	destination := filepath.Join(playbackDirectory(file), variant)
	partial := destination + ".partial"

	err = os.RemoveAll(partial)
	if err != nil {
		return errors.Wrap(err, "clear incomplete playback cache")
	}

	err = os.MkdirAll(partial, 0o700)
	if err != nil {
		return errors.Wrap(err, "create playback cache")
	}

	defer func() {
		cleanupErr := os.RemoveAll(partial)
		if cleanupErr != nil {
			zerolog.Ctx(ctx).Error().Err(cleanupErr).Msg("playback.cleanup.failed")
		}

		r.invalidatePreparedSize()
	}()

	err = r.encodePlayback(ctx, file, variant, partial, startedAt)
	if err != nil {
		return errors.Wrap(err, "prepare playback tracks")
	}

	err = os.Rename(partial, destination)

	return errors.Wrap(err, "publish playback cache")
}

func (r *Service) encodePlayback(
	ctx context.Context, file *dto.FileEntity, variant, directory string, startedAt time.Time,
) error {
	source, err := filepath.Abs(file.Location())
	if err != nil {
		return errors.Wrap(err, "resolve playback source")
	}

	if variant == "" {
		media, err := r.ffmpegService.PreparePlayback(ctx, source, directory, file.PlaybackFormat())
		if err != nil {
			return errors.Wrap(err, "encode original playback")
		}

		media.PrepareMillis = time.Since(startedAt).Milliseconds()

		return writePlaybackMetadata(directory, playbackManifest, media)
	}

	err = r.encodeProfile(ctx, file, source, directory, variant)
	if err != nil {
		return errors.Wrap(err, "encode playback profile")
	}

	return writePlaybackMetadata(directory, variantManifest,
		PrepareProgress{State: PlaybackReady, Elapsed: time.Since(startedAt).Milliseconds()})
}

func (r *Service) encodeProfile(ctx context.Context, file *dto.FileEntity, source, directory, variant string) error {
	if variant == AudioMono {
		media, err := readPlaybackMedia(file)
		if err != nil {
			return errors.Wrap(err, "load original audio tracks")
		}

		return r.ffmpegService.PrepareMono(ctx, source, directory, file.PlaybackFormat(), media.Audio)
	}

	original, err := filepath.Abs(playbackDirectory(file))
	if err != nil {
		return errors.Wrap(err, "resolve original HLS directory")
	}

	percent := 50
	if variant == VideoReduced {
		percent = 80
	}

	return r.ffmpegService.PrepareReduced(ctx, original, directory, percent)
}

func writePlaybackMetadata(directory, name string, value any) error {
	content, err := json.Marshal(value)
	if err != nil {
		return errors.Wrap(err, "encode playback metadata")
	}

	err = os.WriteFile(filepath.Join(directory, name), content, 0o600)

	return errors.Wrap(err, "write playback metadata")
}

func annotatePreparation(download *activeDownload, file *dto.FileEntity) {
	if !file.Completed || !file.IsVideo() {
		return
	}

	original := download.playback[playbackKey(file, "")]
	state := jobProgress(original).State

	for _, variant := range []string{VideoSaver, VideoReduced, AudioMono} {
		profileState := jobProgress(download.playback[playbackKey(file, variant)]).State
		state = activePreparation(state, profileState)
	}

	if state != PlaybackIdle {
		file.Preparation = string(state)
	}
}

func activePreparation(current, next PlaybackState) PlaybackState {
	switch {
	case current == PlaybackPreparing || next == PlaybackPreparing:
		return PlaybackPreparing
	case current == PlaybackQueued || next == PlaybackQueued:
		return PlaybackQueued
	case current == PlaybackFailed || next == PlaybackFailed:
		return PlaybackFailed
	default:
		return PlaybackIdle
	}
}
