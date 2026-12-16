package torrentorservice

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/stretchr/testify/require"
)

func TestSingleFileTorrentSurvivesRestart(t *testing.T) {
	t.Parallel()

	magnet, stopSeeder := makeLocalMagnet(t)
	dataDir, unpackDir := t.TempDir(), t.TempDir()
	service, stop := newTestService(t, dataDir, unpackDir)

	ctx, cancel := context.WithCancel(t.Context())

	torrent, err := service.DownloadAndSaveFromMagnet(ctx, magnet)

	cancel()
	require.NoError(t, err)

	infoHash := torrent.InfoHash
	requireTorrentCompleted(t, service, infoHash)
	require.Len(t, service.ListOpenTorrents(), 1)

	snapshot, ok := service.GetTorrentByInfoHash(infoHash)
	require.True(t, ok)

	file := snapshot.FilePathMap[sampleName]
	require.NotNil(t, file)
	require.True(t, file.Completed)

	content, err := os.ReadFile(file.Location())
	require.NoError(t, err)
	require.Equal(t, sampleData, string(content))

	duplicate, err := service.DownloadAndSaveFromMagnet(t.Context(), magnet)
	require.NoError(t, err)
	require.Equal(t, infoHash, duplicate.InfoHash)
	require.Len(t, service.ListOpenTorrents(), 1)

	stop()
	stopSeeder()

	restored, _ := newTestService(t, dataDir, unpackDir)
	require.NoError(t, restored.restartDownloadForAllTorrents(t.Context()))
	requireTorrentCompleted(t, restored, infoHash)

	persisted, ok := restored.GetTorrentByInfoHash(infoHash)
	require.True(t, ok)
	require.Equal(t, snapshot.CreatedAt, persisted.CreatedAt)

	deleted, err := restored.DeleteTorrentByInfoHash(infoHash)
	require.NoError(t, err)
	require.True(t, deleted)
	require.NoDirExists(t, filepath.Join(dataDir, infoHash.String()))
	require.NoFileExists(t, restored.metadataPath(infoHash))

	require.NoError(t, restored.restartDownloadForAllTorrents(t.Context()))
	require.Empty(t, restored.ListOpenTorrents())
}

func TestDeleteCanRetryAfterRemovingMetadataFails(t *testing.T) {
	t.Parallel()

	magnet, _ := makeLocalMagnet(t)
	service, _ := newTestService(t, t.TempDir(), t.TempDir())

	torrent, err := service.DownloadAndSaveFromMagnet(t.Context(), magnet)
	require.NoError(t, err)

	metadataPath := service.metadataPath(torrent.InfoHash)
	require.NoError(t, os.Rename(metadataPath, metadataPath+".bak"))
	require.NoError(t, os.Mkdir(metadataPath, 0o700))

	blocker := filepath.Join(metadataPath, "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("block"), 0o600))

	deleted, err := service.DeleteTorrentByInfoHash(torrent.InfoHash)
	require.Error(t, err)
	require.False(t, deleted)

	require.NoError(t, os.Remove(blocker))
	require.NoError(t, os.Remove(metadataPath))
	require.NoError(t, os.Rename(metadataPath+".bak", metadataPath))

	deleted, err = service.DeleteTorrentByInfoHash(torrent.InfoHash)
	require.NoError(t, err)
	require.True(t, deleted)
	require.Empty(t, service.ListOpenTorrents())
}

func requireTorrentCompleted(t *testing.T, service *Service, infoHash metainfo.Hash) {
	t.Helper()

	require.Eventually(t, func() bool {
		entity, ok := service.GetTorrentByInfoHash(infoHash)

		return ok && entity.Completed
	}, 8*time.Second, 25*time.Millisecond)
}
