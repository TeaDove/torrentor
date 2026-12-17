package torrentorservice

import (
	"context"
	"math"
	"time"

	"github.com/teadove/torrentor/internal/dto"
)

const progressSamplePeriod = 2 * time.Second

func (r *Service) monitorProgress(ctx context.Context) {
	ticker := time.NewTicker(progressSamplePeriod)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.updateProgress()
		}
	}
}

func (r *Service) updateProgress() {
	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	now := time.Now()

	for infoHash, download := range r.hashToTorrent {
		if download.removing || (download.entity.Completed && download.entity.Progress.Percent == 100) {
			continue
		}

		if download.prioritizing {
			control := r.controls.Torrents[infoHash.String()]
			if !download.hasPendingPriority(control) {
				download.setFilePriorities(control, false)
			}
		}

		download.sampleProgress(now, false)
	}
}

func (d *activeDownload) sampleProgress(now time.Time, resetSpeed bool) {
	elapsed := now.Sub(d.sampledAt)
	if resetSpeed || d.sampledAt.IsZero() {
		elapsed = 0
	}

	d.sampledAt = now

	var downloadedTotal, sizeTotal int64

	for _, file := range d.entity.FileHashMap {
		size := file.Obj.Length()

		downloaded := size
		if !file.Completed {
			downloaded = file.Obj.BytesCompleted()
		}

		active := !d.entity.DownloadPaused && !file.Queued
		file.Progress = measureProgress(file.Progress, downloaded, size, elapsed, active)
		downloadedTotal += file.Progress.BytesDownloaded
		sizeTotal += size
	}

	d.entity.Progress = measureProgress(d.entity.Progress, downloadedTotal, sizeTotal, elapsed, !d.entity.DownloadPaused)
}

func measureProgress(
	previous dto.DownloadProgress,
	downloaded, size int64,
	elapsed time.Duration,
	active bool,
) dto.DownloadProgress {
	downloaded = max(0, min(downloaded, size))
	progress := dto.DownloadProgress{BytesDownloaded: downloaded, Percent: 100}

	if downloaded < size {
		progress.Percent = 100 * float64(downloaded) / float64(size)
	}

	if active && elapsed > 0 && downloaded > previous.BytesDownloaded && downloaded < size {
		progress.BytesPerSecond = float64(downloaded-previous.BytesDownloaded) / elapsed.Seconds()
	}

	switch {
	case downloaded >= size:
		progress.ETASeconds = new(float64(0))
	case progress.BytesPerSecond > 0:
		progress.ETASeconds = new(math.Ceil(float64(size-downloaded) / progress.BytesPerSecond))
	}

	return progress
}
