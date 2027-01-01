package torrentorservice

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
)

func TestPlaybackETAUsesRecentMeasurementsAndExpiresWhenStalled(t *testing.T) {
	t.Parallel()

	var job playbackJob

	now := time.Now()

	job.observe(ffmpegservice.EncodeProgress{Processed: 10, Total: 200, Speed: 10}, now.Add(-22*time.Second))
	require.Zero(t, job.remaining(now.Add(-22*time.Second)))

	job.observe(ffmpegservice.EncodeProgress{Processed: 100, Total: 200, Speed: 10}, now.Add(-8*time.Second))
	job.observe(ffmpegservice.EncodeProgress{Processed: 116, Total: 200, Speed: 10}, now)
	require.InDelta(t, 42, job.remaining(now), 0.01)

	job.observe(ffmpegservice.EncodeProgress{Processed: 116, Total: 200, Speed: 10}, now.Add(5*time.Second))
	require.Zero(t, job.remaining(now.Add(5*time.Second)))

	job.observe(ffmpegservice.EncodeProgress{Stage: 1, Processed: 130, Total: 200}, now.Add(6*time.Second))
	require.Zero(t, job.remaining(now.Add(6*time.Second)))
}

func TestQueueEstimateUsesFinishedProfileRate(t *testing.T) {
	t.Parallel()

	now := time.Now()
	file := &dto.FileEntity{PathHash: "sample", Meta: dto.Metadata{Duration: 100}}
	job := &playbackJob{startedAt: now.Add(-20 * time.Second)}
	job.observe(ffmpegservice.EncodeProgress{Processed: 10, Total: 100}, now.Add(-10*time.Second))
	job.observe(ffmpegservice.EncodeProgress{Processed: 20, Total: 100}, now)

	download := &activeDownload{
		entity:   &dto.TorrentEntity{FileHashMap: map[string]*dto.FileEntity{file.PathHash: file}},
		playback: map[string]*playbackJob{playbackKey(file, VideoSaver): job},
	}
	require.InDelta(t, 1, download.estimatedPlaybackRates(now)[VideoSaver], 0.01)

	download.recordPlaybackRate(VideoSaver, 0.3)
	require.InDelta(t, 0.3, download.estimatedPlaybackRates(now)[VideoSaver], 0.01)
}
