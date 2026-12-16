package ffmpeg_service

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMKVExportMP4(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	directory := t.TempDir()
	input := filepath.Join(directory, "input.mkv")
	output := filepath.Join(directory, "output.mp4")

	command := exec.CommandContext(ctx, "ffmpeg",
		"-v", "error",
		"-f", "lavfi", "-i", "color=c=black:s=16x16:r=10",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono",
		"-t", "0.3", "-c:v", "mpeg4", "-c:a", "aac", "-threads", "1",
		input,
	)

	err := command.Run()
	require.NoError(t, err)

	service, err := NewService(ctx)
	require.NoError(t, err)

	inputMetadata, err := service.ExportMetadata(ctx, input)
	require.NoError(t, err)
	require.Len(t, inputMetadata.Streams, 2)

	err = service.MKVExportMP4(ctx, input, 0, output)
	require.NoError(t, err)

	outputMetadata, err := service.ExportMetadata(ctx, output)
	require.NoError(t, err)
	require.Len(t, outputMetadata.Streams, 2)
	require.Equal(t, "mpeg4", outputMetadata.Streams[0].CodecName)
	require.Equal(t, "aac", outputMetadata.Streams[1].CodecName)
}
