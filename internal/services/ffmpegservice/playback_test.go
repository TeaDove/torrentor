package ffmpegservice

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreparePlaybackPreservesAlternateAudioAndSubtitles(t *testing.T) {
	t.Parallel()

	const cue = "Fixture subtitle"

	directory := t.TempDir()
	source := filepath.Join(directory, "fixture.mkv")
	subtitle := filepath.Join(directory, "fixture.srt")
	require.NoError(t, os.WriteFile(subtitle, []byte("1\n00:00:00,000 --> 00:00:01,000\n"+cue+"\n"), 0o600))

	command := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error",
		"-f", "lavfi", "-i", "color=black:s=64x64:r=10",
		"-f", "lavfi", "-i", "sine=frequency=440",
		"-f", "lavfi", "-i", "sine=frequency=880",
		"-i", subtitle, "-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s", "-map", "3:s",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-threads:v", "1", "-c:a", "aac",
		"-c:s", "srt", "-metadata:s:a:0", "language=jpn", "-metadata:s:a:1", "language=rus",
		"-disposition:a:0", "0", "-disposition:a:1", "default", "-disposition:s:0", "forced", "-t", "1", source)

	require.NoError(t, command.Run())

	service, err := NewService(t.Context())
	require.NoError(t, err)

	var updates []EncodeProgress

	media, err := service.PreparePlayback(t.Context(), source, directory, "matroska", func(progress EncodeProgress) {
		updates = append(updates, progress)
	})
	require.NoError(t, err)
	require.Len(t, media.Audio, 2)
	require.Equal(t, "ja", media.Audio[0].Language)
	require.False(t, media.Audio[0].Default)
	require.Equal(t, "ru", media.Audio[1].Language)
	require.True(t, media.Audio[1].Default)
	require.Len(t, media.Subtitles, 2)
	require.True(t, media.Subtitles[1].Available)
	checkSubtitleProgress(t, updates)
	require.True(t, media.Subtitles[0].Forced)
	require.True(t, media.Subtitles[0].Available)

	master, err := os.ReadFile(filepath.Join(directory, "master.m3u8"))
	require.NoError(t, err)
	require.Contains(t, string(master), "URI=\"audio-1.m3u8\"")
	require.Contains(t, string(master), "URI=\"audio-2.m3u8\"")
	require.Contains(t, string(master), "#EXT-X-STREAM-INF:BANDWIDTH=")

	video, err := os.ReadFile(filepath.Join(directory, "video.m3u8"))
	require.NoError(t, err)
	require.Contains(t, string(video), "#EXT-X-ENDLIST")

	subtitles, err := os.ReadFile(filepath.Join(directory, "subtitle-"+media.Subtitles[0].ID+".vtt"))
	require.NoError(t, err)
	require.Contains(t, string(subtitles), cue)
}

func checkSubtitleProgress(t *testing.T, updates []EncodeProgress) {
	t.Helper()

	require.NotEmpty(t, updates)
	total := updates[0].Total
	require.Positive(t, total)

	var previous float64

	nextStage := 0

	for _, update := range updates {
		require.Equal(t, 2, update.Subtitles)
		require.InDelta(t, total, update.Total, 0.001)
		require.GreaterOrEqual(t, update.Processed, previous)

		if update.Stage == nextStage {
			require.InDelta(t, float64(nextStage)/3, update.Processed/total, 0.001)

			nextStage++
		}

		previous = update.Processed
	}

	require.Equal(t, 3, nextStage)
	require.InDelta(t, total, previous, 0.001)
}
