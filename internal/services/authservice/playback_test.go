package authservice

import (
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestPlaybackChoicesArePerProfileAndVideo(t *testing.T) {
	t.Parallel()

	const (
		profile  = "Viewer"
		password = "fixture playback passphrase"
	)

	ctx := t.Context()
	directory := t.TempDir()
	service, err := New(ctx, directory, password)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })

	_, err = service.Login(ctx, profile, password, "")
	require.NoError(t, err)

	_, err = service.Login(ctx, "Other viewer", password, "")
	require.NoError(t, err)

	choice := PlaybackChoice{Audio: "2", Subtitle: "3"}
	require.NoError(t, service.SavePlaybackChoice(ctx, profile, "torrent", "video", choice, "ja", "en"))

	reopened, err := New(ctx, directory, password)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })

	saved, err := reopened.PlaybackPreferences(ctx, profile, "torrent", "video")
	require.NoError(t, err)
	require.Equal(t, &choice, saved.Choice)

	otherVideo, err := reopened.PlaybackPreferences(ctx, profile, "torrent", "other-video")
	require.NoError(t, err)
	require.Nil(t, otherVideo.Choice)
	require.Equal(t, "ja", otherVideo.AudioLanguage)
	require.Equal(t, "en", otherVideo.SubtitleLanguage)

	otherProfile, err := reopened.PlaybackPreferences(ctx, "Other viewer", "torrent", "video")
	require.NoError(t, err)
	require.Equal(t, PlaybackPreferences{}, otherProfile)

	choice.Subtitle = ""
	require.NoError(t, reopened.SavePlaybackChoice(ctx, profile, "torrent", "video", choice, "ja", ""))

	saved, err = reopened.PlaybackPreferences(ctx, profile, "torrent", "video")
	require.NoError(t, err)
	require.Equal(t, &choice, saved.Choice)
}
