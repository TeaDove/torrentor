package torrentorservice

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
)

func TestPrepareSummaryIncludesQueuedProfilesAndSerialWork(t *testing.T) {
	t.Parallel()

	const duration = 100
	first := &dto.FileEntity{PathHash: "first", Meta: dto.Metadata{Duration: duration}}
	second := &dto.FileEntity{PathHash: "second", Meta: dto.Metadata{Duration: duration}}
	now := time.Now()
	job := &playbackJob{startedAt: now.Add(-20 * time.Second)}
	job.observe(ffmpegservice.EncodeProgress{Processed: 28, Total: duration}, now.Add(-6*time.Second))
	job.observe(ffmpegservice.EncodeProgress{Processed: 40, Total: duration}, now)

	download := &activeDownload{playback: map[string]*playbackJob{playbackKey(first, VideoSaver): job}}
	summary := prepareSummary{now: now}

	summary.addFile(download, first, map[string]PlaybackState{
		"": PlaybackReady, VideoSaver: PlaybackQueued, VideoReduced: PlaybackQueued,
	}, map[string]float64{VideoReduced: 0.3}, true)
	summary.addFile(download, second, map[string]PlaybackState{
		"": PlaybackReady, VideoReduced: PlaybackQueued,
	}, map[string]float64{VideoReduced: 0.3}, true)

	result := summary.result()
	require.Equal(t, 1, result.Running)
	require.Equal(t, 2, result.Queued)
	require.Equal(t, 2, result.Ready)
	require.Equal(t, new(48), result.Percent)
	require.Equal(t, new(int64(60)), result.ETASeconds)

	summary.addFile(download, second, map[string]PlaybackState{AudioMono: PlaybackQueued}, nil, true)
	require.Nil(t, summary.result().ETASeconds)
}

func TestTorrentPrepareETAIncludesJobsUsingSharedSlots(t *testing.T) {
	t.Parallel()

	work := []prepareChain{
		{steps: []float64{50}, running: true},
		{steps: []float64{120}, running: true},
		{steps: []float64{30}, scoped: true},
	}

	require.InDelta(t, 80, estimatePrepareTime(work), 0.01)

	work[0].unknown = true
	require.Zero(t, estimatePrepareTime(work))
}

func TestPrepareETAQueuesLaterProfilesBehindWaitingFiles(t *testing.T) {
	t.Parallel()

	work := []prepareChain{
		{steps: []float64{10, 90}, running: true},
		{steps: []float64{10, 90}, running: true},
		{steps: []float64{20}, scoped: true},
	}

	require.InDelta(t, 30, estimatePrepareTime(work), 0.01)

	work[0].scoped = true
	work[2].scoped = false

	require.InDelta(t, 100, estimatePrepareTime(work), 0.01)
}

func TestSubtitlePreparationInFileAndStats(t *testing.T) {
	t.Parallel()

	now := time.Now()
	file := &dto.FileEntity{PathHash: "video"}
	job := &playbackJob{startedAt: now.Add(-time.Minute)}
	plan := map[string]PlaybackState{"": PlaybackQueued}
	download := &activeDownload{
		playback:      map[string]*playbackJob{playbackKey(file, ""): job},
		playbackPlans: map[string]map[string]PlaybackState{file.PathHash: plan},
	}

	job.observe(ffmpegservice.EncodeProgress{Subtitles: 2, Processed: 10, Total: 300}, now.Add(-20*time.Second))
	job.observe(ffmpegservice.EncodeProgress{Subtitles: 2, Processed: 90, Total: 300}, now.Add(-10*time.Second))
	require.Zero(t, job.remaining(now.Add(-10*time.Second)))

	job.observe(ffmpegservice.EncodeProgress{
		Stage: 1, Subtitles: 2, Processed: 100, Total: 300,
	}, now.Add(-8*time.Second))
	job.observe(ffmpegservice.EncodeProgress{Stage: 1, Subtitles: 2, Processed: 150, Total: 300}, now)
	annotatePreparation(download, file)
	require.Equal(t, 1, file.PrepareSubtitle)
	require.Equal(t, 2, file.PrepareSubtitles)
	require.Equal(t, new(50), file.PreparePercent)
	require.Equal(t, new(int64(24)), file.PrepareETASeconds)

	summary := prepareSummary{now: now}
	summary.addFile(download, file, plan, nil, true)
	result := summary.result()
	require.Equal(t, 1, result.SubtitlesRunning)
	require.Equal(t, new(50), result.Percent)
	require.Equal(t, file.PrepareETASeconds, result.ETASeconds)

	job.observe(ffmpegservice.EncodeProgress{Stage: 2, Subtitles: 2, Processed: 200, Total: 300}, now)
	progress := jobProgress(job)
	require.Equal(t, 2, progress.Subtitle)
	require.Equal(t, new(66), progress.Percent)
	require.Nil(t, progress.ETASeconds)
}
