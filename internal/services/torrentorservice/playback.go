package torrentorservice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

const (
	playbackManifest    = "tracks.json"
	variantManifest     = "prepared.json"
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

const (
	VideoReduced = "80"
	VideoSaver   = "50"
	AudioMono    = "mono"
)

type playbackJob struct {
	cancel    context.CancelFunc
	done      chan struct{}
	startedAt time.Time
	failed    bool
	prewarm   bool
}

type PrepareProgress struct {
	State   PlaybackState `json:"state"`
	Elapsed int64         `json:"elapsedMillis,omitempty"`
}

type Playback struct {
	PrepareProgress
	Media    *dto.PlaybackMedia         `json:"media,omitempty"`
	Profiles map[string]PrepareProgress `json:"profiles,omitempty"`
}

var ErrPlaybackUnavailable = errors.New("playback requires a completed video")

func (r *Service) Playback(file *dto.FileEntity) (Playback, error) {
	if !file.IsVideo() || !file.Completed {
		return Playback{}, ErrPlaybackUnavailable
	}

	statuses, err := r.playbackStatuses(file)
	if err != nil {
		return Playback{}, errors.Wrap(err, "get playback jobs")
	}

	result := Playback{PrepareProgress: statuses[""], Profiles: statuses}
	delete(statuses, "")

	media, err := readPlaybackMedia(file)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}

	if err != nil {
		return Playback{}, errors.Wrap(err, "read original playback")
	}

	media.Subtitles = append(media.Subtitles, matchingSidecars(file)...)
	result.Media = &media
	result.PrepareProgress = PrepareProgress{State: PlaybackReady, Elapsed: media.PrepareMillis}

	for variant := range statuses {
		ready, err := readVariantProgress(file, variant)
		if err == nil {
			statuses[variant] = ready

			continue
		}

		if !errors.Is(err, os.ErrNotExist) {
			return Playback{}, errors.Wrap(err, "read playback profile")
		}
	}

	return result, nil
}

func (r *Service) playbackStatuses(file *dto.FileEntity) (map[string]PrepareProgress, error) {
	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	download := r.hashToTorrent[file.Torrent.InfoHash]
	if download == nil || download.removing {
		return nil, ErrDownloadNotFound
	}

	statuses := make(map[string]PrepareProgress, 4)
	for _, variant := range []string{"", VideoReduced, VideoSaver, AudioMono} {
		statuses[variant] = jobProgress(download.playback[playbackKey(file, variant)])
	}

	return statuses, nil
}

func jobProgress(job *playbackJob) PrepareProgress {
	switch {
	case job == nil:
		return PrepareProgress{State: PlaybackIdle}
	case job.failed:
		return PrepareProgress{State: PlaybackFailed}
	case job.startedAt.IsZero():
		return PrepareProgress{State: PlaybackQueued}
	default:
		return PrepareProgress{State: PlaybackPreparing, Elapsed: time.Since(job.startedAt).Milliseconds()}
	}
}

func (r *Service) StartPlayback(ctx context.Context, file *dto.FileEntity, retry bool) (Playback, error) {
	return r.StartPlaybackProfile(ctx, file, "", retry)
}

func (r *Service) StartPlaybackProfile(
	ctx context.Context, file *dto.FileEntity, variant string, retry bool,
) (Playback, error) {
	err := r.ensurePlayback(ctx, file, variant, retry, false)
	if err != nil {
		return Playback{}, errors.Wrap(err, "schedule playback")
	}

	return r.Playback(file)
}

func readPlaybackMedia(file *dto.FileEntity) (dto.PlaybackMedia, error) {
	var media dto.PlaybackMedia

	content, err := os.ReadFile(filepath.Join(playbackDirectory(file), playbackManifest))
	if err != nil {
		return media, errors.Wrap(err, "read playback metadata")
	}

	err = json.Unmarshal(content, &media)

	return media, errors.Wrap(err, "parse playback metadata")
}

func readVariantProgress(file *dto.FileEntity, variant string) (PrepareProgress, error) {
	var progress PrepareProgress

	content, err := os.ReadFile(filepath.Join(playbackDirectory(file), variant, variantManifest))
	if err != nil {
		return progress, errors.Wrap(err, "read profile metadata")
	}

	err = json.Unmarshal(content, &progress)

	return progress, errors.Wrap(err, "parse profile metadata")
}

func playbackDirectory(file *dto.FileEntity) string {
	return filepath.Join(file.LocationInUnpack(), "playback-v1")
}
