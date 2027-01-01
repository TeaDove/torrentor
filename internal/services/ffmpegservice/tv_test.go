package ffmpegservice

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTVRemux(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.mkv")
	command := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin",
		"-f", "lavfi", "-i", "testsrc2=s=160x90:r=24", "-f", "lavfi", "-i", "sine=frequency=600",
		"-f", "lavfi", "-i", "sine=frequency=300:sample_rate=48000",
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-c:v", "libx264", "-threads:v", "1", "-g", "53",
		"-sc_threshold", "0", "-c:a", "aac", "-t", "12", path)
	require.NoError(t, command.Run())

	service, err := NewService(ctx)
	require.NoError(t, err)
	media, err := service.PreparePlayback(ctx, path, dir, "matroska", nil)
	require.NoError(t, err)
	require.Len(t, media.Audio, 2)

	video, err := NewTVStream(dir, "", "", media.Audio[1].ID)
	require.NoError(t, err)

	list := string(video.Playlist())
	require.Contains(t, list, "#EXT-X-VERSION:3\n")
	require.Contains(t, list, "\n0.ts\n")
	require.Contains(t, list, "\n2.ts\n#EXT-X-ENDLIST")
	require.NotContains(t, list, "#EXT-X-MAP")
	require.NotContains(t, list, "#EXT-X-MEDIA:")
	require.NotContains(t, list, ".m4s")
	require.False(t, video.HasSegment(-1))
	require.False(t, video.HasSegment(3))

	last, err := video.Segment(ctx, 2)
	require.NoError(t, err)
	packets := tvPackets(t, last)
	require.Greater(t, packets[0].DTS, int64(8*90000))

	var joined bytes.Buffer

	for i := range 2 {
		segment, segmentErr := video.Segment(ctx, i)
		require.NoError(t, segmentErr)
		joined.Write(segment)
	}

	joined.Write(last)
	verifyTVPackets(t, joined.Bytes())
	checkTVAudio(t, filepath.Join(dir, "audio-"+media.Audio[1].ID+".m3u8"), joined.Bytes())

	silent, err := NewTVStream(dir, "", "", "")
	require.NoError(t, err)
	segment, err := silent.Segment(ctx, 1)
	require.NoError(t, err)

	for _, packet := range tvPackets(t, segment) {
		require.Equal(t, "video", packet.Type)
	}
}

type tvPacket struct {
	Type     string `json:"codec_type"`
	DTS      int64  `json:"dts"`
	Duration int64  `json:"duration"`
}

func tvPackets(t *testing.T, data []byte) []tvPacket {
	t.Helper()

	command := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-f", "mpegts",
		"-show_entries", "packet=codec_type,dts,duration", "-of", "json", "pipe:0")
	command.Stdin = bytes.NewReader(data)
	output, err := command.Output()
	require.NoError(t, err)

	var result struct {
		Packets []tvPacket `json:"packets"`
	}

	require.NoError(t, json.Unmarshal(output, &result))
	require.NotEmpty(t, result.Packets)

	return result.Packets
}

func verifyTVPackets(t *testing.T, data []byte) {
	t.Helper()

	ends := map[string]int64{}
	counts := map[string]int{}

	for _, packet := range tvPackets(t, data) {
		if previous, ok := ends[packet.Type]; ok {
			require.InDelta(t, previous, packet.DTS, 2*90)
		}

		counts[packet.Type]++
		ends[packet.Type] = packet.DTS + packet.Duration
	}

	require.Equal(t, 12*24, counts["video"])
	require.InDelta(t, 12*48000.0/1024, counts["audio"], 5)
	require.InDelta(t, ends["video"], ends["audio"], 9000)
}

func checkTVAudio(t *testing.T, original string, data []byte) {
	t.Helper()

	originalCommand := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", original,
		"-map", "0:a", "-c", "copy", "-f", "adts", "pipe:1")
	want, err := originalCommand.Output()
	require.NoError(t, err)
	require.NotEmpty(t, want)

	originalPackets := audioHashes(t, "aac", want)
	outputPackets := audioHashes(t, "mpegts", data)
	require.Len(t, outputPackets, len(originalPackets))
	require.Equal(t, originalPackets, outputPackets)
}

func audioHashes(t *testing.T, format string, data []byte) []string {
	t.Helper()

	command := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-f", format, "-i", "pipe:0",
		"-select_streams", "a:0", "-show_data_hash", "sha256", "-show_entries", "packet=data_hash", "-of", "json")
	command.Stdin = bytes.NewReader(data)
	output, err := command.Output()
	require.NoError(t, err)

	var result struct {
		Packets []struct {
			Hash string `json:"data_hash"`
		} `json:"packets"`
	}

	require.NoError(t, json.Unmarshal(output, &result))
	require.NotEmpty(t, result.Packets)

	hashes := make([]string, 0, len(result.Packets))

	for _, packet := range result.Packets {
		require.NotEmpty(t, packet.Hash)
		hashes = append(hashes, packet.Hash)
	}

	return hashes
}

func TestTVPlaylistRejectsUnexpectedPaths(t *testing.T) {
	t.Parallel()

	for index, value := range []string{"../video.m4s", "segment-video-000001.m4s", "a|b.m4s"} {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			content := strings.Join([]string{"#EXTM3U", "#EXTINF:4,", value, "#EXT-X-ENDLIST"}, "\n")
			require.NoError(t, os.WriteFile(filepath.Join(dir, videoPlaylist), []byte(content), 0o600))
			_, err := NewTVStream(dir, "", "", "")
			require.Error(t, err)
		})
	}
}
