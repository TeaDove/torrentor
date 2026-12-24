package webapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVideoSegment(t *testing.T) {
	t.Parallel()

	const segment = "segment-video-000012.m4s"

	for _, profile := range []string{"", "50", "80"} {
		t.Run("profile "+profile, func(t *testing.T) {
			t.Parallel()

			request := segment
			if profile != "" {
				request = profile + "/" + segment
			}

			actual, name, valid := videoSegment(request)
			require.True(t, valid)
			require.Equal(t, profile, actual)
			require.Equal(t, segment, name)
		})
	}

	for _, request := range []string{
		"../" + segment, "/" + segment, "50/../" + segment, "mono/" + segment,
		"init-video.mp4", "master.m3u8", "segment-audio-1-000012.m4s", "segment-video-000/12.m4s",
		"segment-video-000012.m4s?extra", "segment-video-000012.mp4", "segment-video-.m4s",
	} {
		t.Run(request, func(t *testing.T) {
			t.Parallel()

			_, _, valid := videoSegment(request)
			require.False(t, valid)
		})
	}
}
