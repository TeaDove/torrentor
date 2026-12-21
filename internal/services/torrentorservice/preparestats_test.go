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
	download := &activeDownload{playback: map[string]*playbackJob{
		playbackKey(first, VideoSaver): {
			startedAt: time.Now(),
			progress:  ffmpegservice.EncodeProgress{Processed: 40, Total: duration, Speed: 2},
		},
	}}

	var summary prepareSummary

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
		{duration: 50, running: true},
		{duration: 120, running: true},
		{duration: 30, scoped: true},
	}

	require.InDelta(t, 80, estimatePrepareTime(work), 0.01)

	work[0].unknown = true
	require.Zero(t, estimatePrepareTime(work))
}
