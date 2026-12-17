package authservice

import (
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestWatchHistoryPreservesCompletionAndLatestPosition(t *testing.T) {
	t.Parallel()

	const (
		profile  = "Viewer"
		password = "fixture history passphrase"
	)

	ctx := t.Context()
	directory := t.TempDir()
	service, err := New(ctx, directory, password)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })

	_, err = service.Login(ctx, profile, password, "")
	require.NoError(t, err)

	entry := WatchEntry{
		TorrentHash: "fixture", PathHash: "video", Title: "Fixture video",
		WatchProgress: WatchProgress{Position: 12, Duration: 30, ObservedAt: 300},
	}
	require.NoError(t, service.SaveWatchProgress(ctx, profile, entry))

	ended := entry
	ended.Position, ended.Completed, ended.ObservedAt = 30, true, 200
	require.NoError(t, service.SaveWatchProgress(ctx, profile, ended))

	stale := entry
	stale.Position, stale.ObservedAt = 5, 100
	require.NoError(t, service.SaveWatchProgress(ctx, profile, stale))

	reopened, err := New(ctx, directory, password)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })

	progress, err := reopened.WatchProgress(ctx, profile, entry.TorrentHash, entry.PathHash)
	require.NoError(t, err)
	require.NotNil(t, progress)
	require.True(t, progress.Completed)
	require.InDelta(t, 12, progress.Position, 0.0001)
	require.Equal(t, int64(300), progress.ObservedAt)

	history, err := reopened.WatchHistory(ctx, profile)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, entry.Title, history[0].Title)
	require.True(t, history[0].Completed)

	torrentProgress, err := reopened.TorrentWatchProgress(ctx, profile, entry.TorrentHash)
	require.NoError(t, err)
	require.Equal(t, map[string]WatchProgress{entry.PathHash: *progress}, torrentProgress)

	otherProgress, err := reopened.TorrentWatchProgress(ctx, "Other viewer", entry.TorrentHash)
	require.NoError(t, err)
	require.Empty(t, otherProgress)

	otherHistory, err := reopened.WatchHistory(ctx, "Other viewer")
	require.NoError(t, err)
	require.Empty(t, otherHistory)
}
