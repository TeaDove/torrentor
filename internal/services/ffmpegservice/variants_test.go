package ffmpegservice

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlaybackProfilesPreserveMediaTimelineAndAudioChoice(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	directory := t.TempDir()
	source := filepath.Join(directory, "fixture.mkv")
	command := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=s=160x90:r=24", "-f", "lavfi", "-i", "sine=frequency=440",
		"-c:v", "libx264", "-threads:v", "1", "-g", "53", "-sc_threshold", "0", "-ac", "2",
		"-c:a", "aac", "-t", "11", source)
	require.NoError(t, command.Run())

	service, err := NewService(ctx)
	require.NoError(t, err)

	media, err := service.PreparePlayback(ctx, source, directory, "matroska", nil)
	require.NoError(t, err)

	original, err := readMediaPlaylist(directory, videoPlaylist)
	require.NoError(t, err)
	require.Greater(t, len(original.keyframes), 1)

	reducedDir := filepath.Join(directory, "50")
	require.NoError(t, os.Mkdir(reducedDir, 0o700))

	var progress EncodeProgress

	err = service.PrepareReduced(ctx, directory, reducedDir, 50, func(update EncodeProgress) {
		progress = update
	})
	require.NoError(t, err)
	require.InDelta(t, original.duration, progress.Total, 1.0/24)
	require.InDelta(t, original.duration, progress.Processed, 0.3)
	require.Positive(t, progress.Speed)

	reduced, err := readMediaPlaylist(reducedDir, videoPlaylist)
	require.NoError(t, err)
	require.Less(t, reduced.bytes, original.bytes)
	require.InDelta(t, original.duration, reduced.duration, 1.0/24)
	require.Len(t, reduced.keyframes, len(original.keyframes))

	monoDir := filepath.Join(directory, "mono")
	require.NoError(t, os.Mkdir(monoDir, 0o700))
	require.NoError(t, service.PrepareMono(ctx, source, monoDir, "matroska", media.Audio, 0, nil))

	monoPlaylist := filepath.Join(monoDir, "audio-"+media.Audio[0].ID+".m3u8")
	channels, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=channels", "-of", "csv=p=0", monoPlaylist).Output()
	require.NoError(t, err)

	reportedChannels := strings.Fields(string(channels))
	require.NotEmpty(t, reportedChannels)

	for _, count := range reportedChannels {
		require.Equal(t, "1", count)
	}

	master, err := MasterPlaylist(directory, "50", "mono", media.Audio)
	require.NoError(t, err)
	require.Contains(t, string(master), "50/video.m3u8")
	require.Contains(t, string(master), "mono/audio-"+media.Audio[0].ID+".m3u8")
}
