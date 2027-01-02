package torrentorservice

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
)

const (
	playbackSampleWindow  = 15 * time.Second
	playbackSampleMinimum = 5 * time.Second
	playbackSampleTimeout = 5 * time.Second
)

type playbackSample struct {
	at       time.Time
	position float64
}

type playbackTiming struct {
	samples     []playbackSample
	lastAdvance time.Time
}

func (r *playbackJob) observe(progress ffmpegservice.EncodeProgress, now time.Time) {
	if progress.Processed < r.progress.Processed {
		return
	}

	if progress.Stage != r.progress.Stage {
		r.timing = playbackTiming{}
	}

	if progress.Processed > r.progress.Processed || r.timing.lastAdvance.IsZero() {
		r.timing.lastAdvance = now
	}

	r.progress = progress

	samples := r.timing.samples
	cutoff := now.Add(-playbackSampleWindow)

	for len(samples) > 0 && samples[0].at.Before(cutoff) {
		samples = samples[1:]
	}

	samples = append(samples, playbackSample{at: now, position: progress.Processed})
	r.timing.samples = samples
}

func (r *playbackJob) remaining(now time.Time) float64 {
	if r.progress.Subtitles > 0 && r.progress.Stage == 0 {
		return 0
	}

	samples := r.timing.samples
	left := r.progress.Total - r.progress.Processed

	if len(samples) < 2 || left <= 0 || now.Sub(r.timing.lastAdvance) >= playbackSampleTimeout {
		return 0
	}

	first, last := samples[0], samples[len(samples)-1]
	span := last.at.Sub(first.at)
	distance := last.position - first.position

	if span < playbackSampleMinimum || distance <= 0 || now.Sub(last.at) >= playbackSampleTimeout {
		return 0
	}

	return left * span.Seconds() / distance
}

func (r *activeDownload) recordPlaybackRate(variant string, rate float64) {
	if r.playbackRates == nil {
		r.playbackRates = make(map[string]float64)
	}

	if prior := r.playbackRates[variant]; prior > 0 {
		rate = (prior*3 + rate) / 4
	}

	r.playbackRates[variant] = rate
}

func (r *activeDownload) seedPlaybackRates(ctx context.Context, file *dto.FileEntity) {
	if file.Meta.Duration <= 0 {
		return
	}

	for variant, state := range r.playbackPlans[file.PathHash] {
		if state != PlaybackReady {
			continue
		}

		elapsed, err := preparedElapsed(file, variant)
		if err != nil {
			zerolog.Ctx(ctx).Warn().Err(err).Str("profile", variant).Msg("playback.timing.read.failed")

			continue
		}

		if elapsed > 0 {
			r.recordPlaybackRate(variant, float64(elapsed)/1000/file.Meta.Duration)
		}
	}
}

func preparedElapsed(file *dto.FileEntity, variant string) (int64, error) {
	if variant == "" {
		media, err := readPlaybackMedia(file)

		return media.PrepareMillis, err
	}

	progress, err := readVariantProgress(file, variant)

	return progress.Elapsed, err
}

func (r *activeDownload) estimatedPlaybackRates(now time.Time) map[string]float64 {
	rates := make(map[string]float64)
	maps.Copy(rates, r.playbackRates)

	for key, job := range r.playback {
		pathHash, variant, _ := strings.Cut(key, "/")
		file := r.entity.FileHashMap[pathHash]

		if job.failed || file == nil || file.Meta.Duration <= 0 || r.playbackRates[variant] > 0 {
			continue
		}

		remaining := job.remaining(now)
		if remaining > 0 {
			rate := (now.Sub(job.startedAt).Seconds() + remaining) / file.Meta.Duration
			rates[variant] = max(rates[variant], rate)
		}
	}

	return rates
}
