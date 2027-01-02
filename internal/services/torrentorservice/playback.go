package torrentorservice

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
)

const (
	playbackFolder      = "playback-v1"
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
	PlaybackBlocked   PlaybackState = "blocked"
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
	queuedAt  time.Time
	startedAt time.Time
	progress  ffmpegservice.EncodeProgress
	timing    playbackTiming
	failed    bool
}

type PrepareProgress struct {
	Subtitle   int           `json:"subtitle,omitempty"`
	Subtitles  int           `json:"subtitles,omitempty"`
	State      PlaybackState `json:"state"`
	Percent    *int          `json:"percent,omitempty"`
	ETASeconds *int64        `json:"etaSeconds,omitempty"`
	Elapsed    int64         `json:"elapsedMillis,omitempty"`
}

type Playback struct {
	PrepareProgress
	SourceBytes     int64                      `json:"sourceBytes"`
	Duration        float64                    `json:"duration,omitempty"`
	SourceAudioRate float64                    `json:"sourceAudioBytesPerSecond,omitempty"`
	TrackBytes      map[string]int64           `json:"trackBytes,omitempty"`
	Media           *dto.PlaybackMedia         `json:"media,omitempty"`
	Profiles        map[string]PrepareProgress `json:"profiles,omitempty"`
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

	key := file.Torrent.InfoHash.String() + "/" + file.PathHash
	result := Playback{
		PrepareProgress: statuses[""], Profiles: statuses,
		SourceBytes: int64(file.Size), Duration: file.Meta.Duration, SourceAudioRate: file.Meta.AudioBytesPerSecond,
		TrackBytes: r.storageUsage().tracks[key],
	}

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
		if variant == AudioMono && len(media.Audio) == 0 {
			statuses[variant] = PrepareProgress{State: PlaybackIdle}

			continue
		}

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

	plan := download.playbackPlans[file.PathHash]
	statuses := make(map[string]PrepareProgress, 4)

	for _, variant := range playbackProfiles() {
		progress := jobProgress(download.playback[playbackKey(file, variant)])
		if progress.State == PlaybackIdle && plan[variant] != "" {
			progress.State = plan[variant]
		}

		statuses[variant] = progress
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
		progress := PrepareProgress{State: PlaybackPreparing, Elapsed: time.Since(job.startedAt).Milliseconds()}
		if job.progress.Subtitles > 0 {
			progress.Subtitle = job.progress.Stage
			progress.Subtitles = job.progress.Subtitles
		}

		if job.progress.Total > 0 {
			progress.Percent = new(min(99, int(100*job.progress.Processed/job.progress.Total)))

			remaining := job.remaining(time.Now())
			if remaining > 0 {
				progress.ETASeconds = new(max(1, int64(math.Ceil(remaining))))
			}
		}

		return progress
	}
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
	return filepath.Join(file.LocationInUnpack(), playbackFolder)
}
