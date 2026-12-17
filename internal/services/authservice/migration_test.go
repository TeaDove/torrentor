package authservice

import (
	"crypto/sha256"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGruvboxMigrationPreservesProfilesAndSessions(t *testing.T) {
	t.Parallel()

	const (
		nickname = "Existing viewer"
		password = "migration fixture passphrase"
	)

	ctx := t.Context()
	directory := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(directory, ".torrentor-auth.sqlite"))
	require.NoError(t, err)

	old := &Service{db: db, password: sha256.Sum256([]byte(password))}
	_, err = db.ExecContext(ctx, schema)
	require.NoError(t, err)

	session, err := old.Login(ctx, nickname, password, "")
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, "UPDATE profiles SET theme = 'dark', show_service_stats = 0")
	require.NoError(t, err)
	require.NoError(t, old.UpdateSubtitleSize(ctx, nickname, "large"))
	require.NoError(t, old.Close())

	current, err := New(ctx, directory, password)
	require.NoError(t, err)

	profile, err := current.SessionProfile(ctx, session.Token)
	require.NoError(t, err)

	preferences := Preferences{Theme: "gruvbox", ShowServiceStats: false}
	require.Equal(t, preferences, profile.Preferences)

	playback, err := current.PlaybackPreferences(ctx, nickname, "fixture torrent", "fixture video")
	require.NoError(t, err)
	require.Equal(t, "large", playback.SubtitleSize)

	persisted, err := current.UpdatePreferences(ctx, nickname, Preferences{Theme: "dark"})
	require.NoError(t, err)
	require.Equal(t, preferences, persisted.Preferences)
	require.NoError(t, current.Close())

	reopened, err := New(ctx, directory, password)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })

	profile, err = reopened.SessionProfile(ctx, session.Token)
	require.NoError(t, err)
	require.Equal(t, preferences, profile.Preferences)
}
