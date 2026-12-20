package torrentorservice

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompletedVideosQueuePlaybackAutomatically(t *testing.T) {
	t.Parallel()

	config := localClientConfig()
	config.Seed = true
	config.DataDir = t.TempDir()
	folder := filepath.Join(config.DataDir, "Video fixture")
	require.NoError(t, os.Mkdir(folder, 0o700))

	fixture := filepath.Join(folder, "first.mkv")
	command := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error",
		"-f", "lavfi", "-i", "color=black:s=64x64:r=10", "-c:v", "libx264",
		"-pix_fmt", "yuv420p", "-threads:v", "1", "-t", "1", fixture)
	require.NoError(t, command.Run())

	content, err := os.ReadFile(fixture)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "second.mkv"), content, 0o600))

	avi := filepath.Join(folder, "third.AVI")
	command = exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error",
		"-f", "lavfi", "-i", "color=black:s=64x64:r=10", "-f", "lavfi", "-i", "sine=frequency=440",
		"-c:v", "mpeg4", "-threads:v", "1", "-c:a", "ac3", "-t", "1", avi)
	require.NoError(t, command.Run())

	info := metainfo.Info{PieceLength: 16 * 1024}
	require.NoError(t, info.BuildFromFilePath(folder))

	magnet, address, _ := seedLocalFixture(t, config, info)
	service, _ := newTestService(t, t.TempDir(), t.TempDir())
	require.Equal(t, 2, cap(service.playbackSlot))

	service.playbackSlot <- struct{}{}
	service.playbackSlot <- struct{}{}

	ctx := t.Context()
	initial, err := service.DownloadAndSaveFromMagnet(ctx, magnet)
	require.NoError(t, err)
	initial.Obj.AddPeers([]torrent.PeerInfo{{Addr: address}})
	requireTorrentCompleted(t, service, initial.InfoHash)

	entity, ok := service.GetTorrentByInfoHash(initial.InfoHash)
	require.True(t, ok)

	files := entity.FlatFiles()
	require.Len(t, files, 3)

	for _, file := range files {
		require.Equal(t, string(PlaybackQueued), file.Preparation)
		require.False(t, file.OriginalReady)

		playback, err := service.Playback(file)
		require.NoError(t, err)
		require.Equal(t, PlaybackQueued, playback.State)
	}

	playback, err := service.StartPlayback(ctx, files[0], true)
	require.NoError(t, err)
	require.Equal(t, PlaybackQueued, playback.State)

	<-service.playbackSlot
	<-service.playbackSlot

	for _, file := range files {
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			playback, err := service.Playback(file)
			require.NoError(collect, err)
			require.Equal(collect, PlaybackReady, playback.State)

			for _, profile := range []string{VideoSaver, VideoReduced} {
				require.Equal(collect, PlaybackReady, playback.Profiles[profile].State)
			}
		}, 30*time.Second, 25*time.Millisecond)
	}
}
