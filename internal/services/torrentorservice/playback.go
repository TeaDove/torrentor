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

const (
	playbackManifest    = "tracks.json"
	playbackTimeout     = 2 * time.Hour
	playbackParallelism = 2
)

type PlaybackState string

const (
	PlaybackIdle      PlaybackState = "idle"
	PlaybackQueued    PlaybackState = "queued"
	PlaybackPreparing PlaybackState = "preparing"
	PlaybackReady     PlaybackState = "ready"
	PlaybackFailed    PlaybackState = "failed"
)

type playbackJob struct {
	cancel  context.CancelFunc
	done    chan struct{}
	started bool
	failed  bool
}

type Playback struct {
	State PlaybackState      `json:"state"`
	Media *dto.PlaybackMedia `json:"media,omitempty"`
}

var ErrPlaybackUnavailable = errors.New("playback requires a completed MKV or AVI video")

func (r *Service) Playback(file *dto.FileEntity) (Playback, error) {
	if file.PlaybackFormat() == "" || !file.Completed {
		return Playback{}, ErrPlaybackUnavailable
	}

	state, err := r.currentPlaybackState(file)
	if err != nil {
		return Playback{}, errors.Wrap(err, "get playback job")
	}

	content, err := os.ReadFile(filepath.Join(playbackDirectory(file), playbackManifest))
	if err == nil {
		var media dto.PlaybackMedia

		err = json.Unmarshal(content, &media)
		if err != nil {
			return Playback{}, errors.Wrap(err, "parse playback metadata")
		}

		media.Subtitles = append(media.Subtitles, matchingSidecars(file)...)

		return Playback{State: PlaybackReady, Media: &media}, nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return Playback{}, errors.Wrap(err, "read playback metadata")
	}

	return Playback{State: state}, nil
}

func (r *Service) currentPlaybackState(file *dto.FileEntity) (PlaybackState, error) {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	download := r.hashToTorrent[file.Torrent.InfoHash]
	if download == nil || download.removing {
		return "", ErrDownloadNotFound
	}

	job := download.playback[file.PathHash]
	if job == nil {
		return PlaybackIdle, nil
	}

	if job.failed {
		return PlaybackFailed, nil
	}

	if job.started {
		return PlaybackPreparing, nil
	}

	return PlaybackQueued, nil
}

func (r *Service) StartPlayback(ctx context.Context, file *dto.FileEntity, retry bool) (Playback, error) {
	err := r.ensurePlayback(ctx, file, retry)
	if err != nil {
		return Playback{}, errors.Wrap(err, "schedule playback")
	}

	return r.Playback(file)
}

func (r *Service) ensurePlayback(ctx context.Context, file *dto.FileEntity, retry bool) error {
	if file.PlaybackFormat() == "" || !file.Completed {
		return ErrPlaybackUnavailable
	}

	release, err := r.beginTorrentOperation(ctx, file.Torrent.InfoHash)
	if err != nil {
		return errors.Wrap(err, "start playback operation")
	}

	defer release()

	state, err := r.currentPlaybackState(file)
	if err != nil {
		return errors.Wrap(err, "get playback job")
	}

	if state != PlaybackIdle && (!retry || state != PlaybackFailed) {
		return nil
	}

	_, err = os.Stat(filepath.Join(playbackDirectory(file), playbackManifest))
	if err == nil {
		return nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "check playback metadata")
	}

	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	download := r.hashToTorrent[file.Torrent.InfoHash]
	if download.playback == nil {
		download.playback = make(map[string]*playbackJob)
	}

	jobContext, cancel := context.WithCancel(r.monitorContext)
	job := &playbackJob{cancel: cancel, done: make(chan struct{})}
	download.playback[file.PathHash] = job

	r.pendingOps.Go(func() { r.runPlaybackJob(jobContext, download, file, job) })

	return nil
}

func (r *Service) runPlaybackJob(
	ctx context.Context,
	download *activeDownload,
	file *dto.FileEntity,
	job *playbackJob,
) {
	defer job.cancel()
	defer close(job.done)

	err := r.preparePlayback(ctx, file, job)
	if err != nil && !errors.Is(err, context.Canceled) {
		zerolog.Ctx(ctx).Error().Err(err).Object("file", file).Msg("playback.prepare.failed")
	}

	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	if download.removing {
		return
	}

	if err != nil {
		job.failed = true

		return
	}

	delete(download.playback, file.PathHash)
}

func (r *Service) preparePlayback(ctx context.Context, file *dto.FileEntity, job *playbackJob) error {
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

	r.hashToTorrentMu.Lock()
	job.started = true
	r.hashToTorrentMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, playbackTimeout)
	defer cancel()

	destination := playbackDirectory(file)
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
	}()

	source, err := filepath.Abs(file.Location())
	if err != nil {
		return errors.Wrap(err, "resolve playback source")
	}

	media, err := r.ffmpegService.PreparePlayback(ctx, source, partial, file.PlaybackFormat())
	if err != nil {
		return errors.Wrap(err, "prepare playback tracks")
	}

	content, err := json.Marshal(media)
	if err != nil {
		return errors.Wrap(err, "encode playback metadata")
	}

	err = os.WriteFile(filepath.Join(partial, playbackManifest), content, 0o600)
	if err != nil {
		return errors.Wrap(err, "write playback metadata")
	}

	err = os.Rename(partial, destination)
	if err != nil {
		return errors.Wrap(err, "publish playback cache")
	}

	return nil
}

func playbackDirectory(file *dto.FileEntity) string {
	return filepath.Join(file.LocationInUnpack(), "playback-v1")
}
