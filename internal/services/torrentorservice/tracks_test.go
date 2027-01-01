package torrentorservice

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/teadove/teasutils/utils/convutils"
)

func TestPreparedTrackSizesSeparateMediaAndIgnorePartialProfiles(t *testing.T) {
	t.Parallel()

	const key = "torrent/file"

	usage := preparedUsage{torrents: make(map[string]convutils.Byte), files: make(map[string]convutils.Byte)}
	for _, path := range []string{
		"playback-v1/segment-video-000000.m4s",
		"playback-v1/segment-video-000001.m4s",
		"playback-v1/segment-audio-1-000000.m4s",
		"playback-v1/mono/segment-audio-1-000000.m4s",
		"playback-v1/50/segment-video-000000.m4s",
		"playback-v1/80.partial/segment-video-000000.m4s",
		"playback-v1.partial/segment-video-000000.m4s",
		"playback-v1/video.m3u8",
	} {
		usage.add(key+"/"+path, 100)
	}

	require.Equal(t, map[string]int64{
		"video": 200, "audio-1": 100, "mono/audio-1": 100, "50/video": 100,
	}, usage.tracks[key])
}
