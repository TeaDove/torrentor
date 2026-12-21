package torrentorservice

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
)

type prepareSummary struct {
	dto.PrepareStats

	progress float64
	work     []prepareChain
}

type prepareChain struct {
	queuedAt time.Time
	duration float64
	running  bool
	scoped   bool
	unknown  bool
}

func playbackRemaining(progress ffmpegservice.EncodeProgress) float64 {
	if progress.Speed <= 0 || progress.Processed <= 0 || progress.Processed >= progress.Total {
		return 0
	}

	return (progress.Total - progress.Processed) / progress.Speed
}

func (r *Service) recordPlaybackRate(variant string, rate float64) {
	if r.playbackRates == nil {
		r.playbackRates = make(map[string]float64)
	}

	if prior := r.playbackRates[variant]; prior > 0 {
		rate = (prior + rate) / 2
	}

	r.playbackRates[variant] = rate
}

func (r *Service) currentPlaybackRatesLocked() map[string]float64 {
	rates := make(map[string]float64)
	maps.Copy(rates, r.playbackRates)

	for _, download := range r.hashToTorrent {
		for key, job := range download.playback {
			pathHash, variant, _ := strings.Cut(key, "/")
			file := download.entity.FileHashMap[pathHash]
			remaining := playbackRemaining(job.progress)

			if !download.removing && !job.failed && file != nil && file.Meta.Duration > 0 && remaining > 0 {
				rate := (time.Since(job.startedAt).Seconds() + remaining) / file.Meta.Duration
				rates[variant] = max(rates[variant], rate)
			}
		}
	}

	return rates
}

func (r *Service) prepareStatsLocked(target *activeDownload) dto.PrepareStats {
	rates := r.currentPlaybackRatesLocked()

	var summary prepareSummary

	for _, download := range r.hashToTorrent {
		if download.removing {
			continue
		}

		inScope := target == nil || target == download
		for pathHash, plan := range download.playbackPlans {
			summary.addFile(download, download.entity.FileHashMap[pathHash], plan, rates, inScope)
		}
	}

	return summary.result()
}

func (r *prepareSummary) addFile(
	download *activeDownload, file *dto.FileEntity, plan map[string]PlaybackState,
	rates map[string]float64, inScope bool,
) {
	var stats dto.PrepareStats

	progress := 0.0
	chain := prepareChain{scoped: inScope}

	for variant, state := range plan {
		job := download.playback[playbackKey(file, variant)]

		switch {
		case state == PlaybackReady:
			stats.Ready++
			progress++
		case state == PlaybackFailed:
			stats.Failed++
		case state == PlaybackBlocked:
			stats.Blocked++
		case job != nil && !job.startedAt.IsZero():
			stats.Running++
			chain.running = true

			if job.progress.Total > 0 {
				progress += min(0.99, job.progress.Processed/job.progress.Total)
			}

			chain.addJob(job, playbackRemaining(job.progress))
		default:
			stats.Queued++

			chain.addJob(job, file.Meta.Duration*rates[variant])
		}
	}

	if stats.Running+stats.Queued > 0 {
		r.work = append(r.work, chain)
	}

	if inScope {
		r.Running += stats.Running
		r.Queued += stats.Queued
		r.Ready += stats.Ready
		r.Failed += stats.Failed
		r.Blocked += stats.Blocked
		r.progress += progress
	}
}

func (r *prepareChain) addJob(job *playbackJob, duration float64) {
	r.duration += duration
	r.unknown = r.unknown || duration <= 0

	if job != nil && (r.queuedAt.IsZero() || job.queuedAt.Before(r.queuedAt)) {
		r.queuedAt = job.queuedAt
	}
}

func (r *prepareSummary) result() dto.PrepareStats {
	stats := r.PrepareStats

	total := r.Running + r.Queued + r.Ready + r.Failed + r.Blocked
	if total > 0 {
		stats.Percent = new(int(math.Floor(100 * r.progress / float64(total))))
	}

	remaining := estimatePrepareTime(r.work)
	if remaining > 0 {
		stats.ETASeconds = new(max(1, int64(math.Ceil(remaining))))
	}

	return stats
}

func estimatePrepareTime(work []prepareChain) float64 {
	var (
		waiting bool
		unknown bool
		active  float64
	)

	for _, chain := range work {
		unknown = unknown || chain.unknown

		if !chain.scoped {
			continue
		}

		if chain.unknown {
			return 0
		}

		waiting = waiting || !chain.running
		active = max(active, chain.duration)
	}

	if !waiting {
		return active
	}

	if unknown {
		return 0
	}

	return predictQueueEnd(work)
}

func predictQueueEnd(work []prepareChain) float64 {
	slices.SortFunc(work, func(first, second prepareChain) int {
		if first.running != second.running {
			if first.running {
				return -1
			}

			return 1
		}

		order := first.queuedAt.Compare(second.queuedAt)
		if order != 0 {
			return order
		}

		return cmp.Compare(second.duration, first.duration)
	})

	var (
		slots [playbackParallelism]float64
		end   float64
	)

	for _, chain := range work {
		slot := slices.Index(slots[:], slices.Min(slots[:]))
		slots[slot] += chain.duration

		if chain.scoped {
			end = max(end, slots[slot])
		}
	}

	return end
}
