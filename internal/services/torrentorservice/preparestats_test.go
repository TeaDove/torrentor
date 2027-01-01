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
