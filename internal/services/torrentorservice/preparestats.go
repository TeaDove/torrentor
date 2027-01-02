package torrentorservice

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/teadove/torrentor/internal/dto"
)

type prepareSummary struct {
	dto.PrepareStats

	now      time.Time
	progress float64
	work     []prepareChain
}

type prepareChain struct {
	queuedAt time.Time
	steps    []float64
	running  bool
	scoped   bool
	unknown  bool
}

type prepareSlot struct {
	chain  prepareChain
	finish float64
}

func (r *Service) prepareStatsLocked(target *activeDownload) dto.PrepareStats {
	summary := prepareSummary{now: time.Now()}

	for _, download := range r.hashToTorrent {
		if download.removing {
			continue
		}

		inScope := target == nil || target == download
		rates := download.estimatedPlaybackRates(summary.now)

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

	for _, variant := range playbackProfiles() {
		state := plan[variant]
		job := download.playback[playbackKey(file, variant)]

		switch {
		case state == "":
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

			if job.progress.Subtitles > 0 && job.progress.Stage > 0 {
				stats.SubtitlesRunning++
			}

			if job.progress.Total > 0 {
				progress += min(0.99, job.progress.Processed/job.progress.Total)
			}

			chain.addJob(job, job.remaining(r.now))
		default:
			stats.Queued++

			chain.addJob(job, file.Meta.Duration*rates[variant])
		}
	}

	if stats.Running+stats.Queued > 0 {
		r.work = append(r.work, chain)
	}

	if inScope {
		r.SubtitlesRunning += stats.SubtitlesRunning
		r.Running += stats.Running
		r.Queued += stats.Queued
		r.Ready += stats.Ready
		r.Failed += stats.Failed
		r.Blocked += stats.Blocked
		r.progress += progress
	}
}

func (r *prepareChain) addJob(job *playbackJob, duration float64) {
	if len(r.steps) == 0 && job != nil {
		r.queuedAt = job.queuedAt
	}

	r.steps = append(r.steps, duration)
	r.unknown = r.unknown || duration <= 0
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

		waiting = waiting || !chain.running || len(chain.steps) > 1
		active = max(active, chain.steps[0])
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
	var slots [playbackParallelism]prepareSlot

	queue := make([]prepareChain, 0, len(work))

	for _, chain := range work {
		if !chain.running {
			queue = append(queue, chain)

			continue
		}

		slot := slices.IndexFunc(slots[:], prepareSlot.free)
		if slot < 0 {
			return 0
		}

		slots[slot] = prepareSlot{chain: chain, finish: chain.steps[0]}
	}

	slices.SortFunc(queue, func(first, second prepareChain) int {
		order := first.queuedAt.Compare(second.queuedAt)
		if order != 0 {
			return order
		}

		return cmp.Compare(second.steps[0], first.steps[0])
	})

	return simulatePrepareQueue(slots, queue)
}

func (r prepareSlot) free() bool {
	return len(r.chain.steps) == 0
}

func simulatePrepareQueue(slots [playbackParallelism]prepareSlot, queue []prepareChain) float64 {
	var (
		now float64
		end float64
	)

	for {
		for index := range slots {
			if slots[index].free() && len(queue) > 0 {
				chain := queue[0]
				queue = queue[1:]
				slots[index] = prepareSlot{chain: chain, finish: now + chain.steps[0]}
			}
		}

		index := nextPrepareFinish(slots)
		if index < 0 {
			return end
		}

		slot := slots[index]
		slots[index] = prepareSlot{}
		now = slot.finish

		if slot.chain.scoped {
			end = now
		}

		next := slot.chain
		next.steps = next.steps[1:]

		if len(next.steps) > 0 {
			queue = append(queue, next)
		}
	}
}

func nextPrepareFinish(slots [playbackParallelism]prepareSlot) int {
	index := -1
	finish := math.Inf(1)

	for candidate, slot := range slots {
		if !slot.free() && slot.finish < finish {
			index = candidate
			finish = slot.finish
		}
	}

	return index
}
