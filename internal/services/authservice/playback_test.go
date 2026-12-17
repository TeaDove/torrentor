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

func TestSubtitlePreferencesStayWithProfileAndTrack(t *testing.T) {
	t.Parallel()

	const nickname = "Subtitle viewer"

	ctx := t.Context()
	service, err := New(ctx, t.TempDir(), "fixture passphrase")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })

	_, err = service.Login(ctx, nickname, "fixture passphrase", "")
	require.NoError(t, err)
	require.NoError(t, service.UpdateSubtitleSize(ctx, nickname, "largest"))
	require.ErrorIs(t, service.UpdateSubtitleSize(ctx, nickname, "oversize"), ErrInvalidSubtitleSize)

	_, err = service.db.ExecContext(ctx, `
        INSERT INTO subtitle_timing (nickname_key, torrent_hash, path_hash, subtitle_id, calibration)
        VALUES (?, ?, ?, ?, ?)
    `, "subtitle viewer", "fixture torrent", "fixture video", "4", `[{"at":0,"offset":0},{"at":1980,"offset":-6}]`)
	require.NoError(t, err)
	require.NoError(t, service.SaveSubtitleDelay(ctx, nickname, "fixture torrent", "fixture video", "4", 1500))

	prefs, err := service.PlaybackPreferences(ctx, nickname, "fixture torrent", "fixture video")
	require.NoError(t, err)
	require.Equal(t, "largest", prefs.SubtitleSize)
	require.Equal(t, SubtitleTiming{DelayMs: 1500, Calibration: []SubtitleCue{{}, {At: 1980, Offset: -6}}},
		prefs.SubtitleTiming["4"])

	prefs, err = service.PlaybackPreferences(ctx, nickname, "fixture torrent", "other video")
	require.NoError(t, err)
	require.Equal(t, "largest", prefs.SubtitleSize)
	require.Empty(t, prefs.SubtitleTiming)

	prefs, err = service.PlaybackPreferences(ctx, "Other viewer", "fixture torrent", "fixture video")
	require.NoError(t, err)
	require.Equal(t, PlaybackPreferences{}, prefs)
}
