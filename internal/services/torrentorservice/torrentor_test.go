package torrentorservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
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

	deleted, err := restored.DeleteTorrentByInfoHash(t.Context(), infoHash)
	require.NoError(t, err)
	require.True(t, deleted)
	require.NoDirExists(t, filepath.Join(dataDir, infoHash.String()))
	require.NoFileExists(t, restored.metadataPath(infoHash))

	require.NoError(t, restored.restartDownloadForAllTorrents(t.Context()))
	require.Empty(t, restored.ListOpenTorrents())
}

func TestInterruptedDeletionFinishesOnRestart(t *testing.T) {
	t.Parallel()

	magnet, _ := makeLocalMagnet(t)
	dataDir, unpackDir := t.TempDir(), t.TempDir()
	service, stop := newTestService(t, dataDir, unpackDir)

	torrent, err := service.DownloadAndSaveFromMagnet(t.Context(), magnet)
	require.NoError(t, err)
	requireTorrentCompleted(t, service, torrent.InfoHash)

	metadataPath := service.metadataPath(torrent.InfoHash)
	require.NoError(t, os.Rename(metadataPath, metadataPath+".bak"))
	require.NoError(t, os.Mkdir(metadataPath, 0o700))

	blocker := filepath.Join(metadataPath, "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("block"), 0o600))

	deleted, err := service.DeleteTorrentByInfoHash(t.Context(), torrent.InfoHash)
	require.Error(t, err)
	require.False(t, deleted)
	require.NoDirExists(t, torrent.RootLocation())
	require.DirExists(t, service.deletionPath(torrent.InfoHash))

	stop()

	require.NoError(t, os.Remove(blocker))
	require.NoError(t, os.Remove(metadataPath))
	require.NoError(t, os.Rename(metadataPath+".bak", metadataPath))

	restored, _ := newTestService(t, dataDir, unpackDir)

	require.NoError(t, restored.restartDownloadForAllTorrents(t.Context()))
	require.Empty(t, restored.ListOpenTorrents())
	require.NoFileExists(t, metadataPath)
	require.NoDirExists(t, restored.deletionPath(torrent.InfoHash))
}

func TestUnresolvedMagnetDoesNotBlockOtherTorrents(t *testing.T) {
	t.Parallel()

	localMagnet, _ := makeLocalMagnet(t)
	service, _ := newTestService(t, t.TempDir(), t.TempDir())
	sourceStarted := make(chan struct{})

	sourceRelease := make(chan struct{})
	defer close(sourceRelease)

	notifySourceStarted := sync.OnceFunc(func() { close(sourceStarted) })
	source := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		notifySourceStarted()
		<-sourceRelease
	}))
	t.Cleanup(source.Close)

	unresolvedMagnet := (&metainfo.Magnet{
		InfoHash: metainfo.HashBytes([]byte("pending metadata fixture")),
		Params:   url.Values{"xs": {source.URL}},
	}).String()

	firstCtx, cancelFirst := context.WithCancel(t.Context())
	defer cancelFirst()

	firstResult := make(chan error, 1)
	go func() {
		_, err := service.DownloadAndSaveFromMagnet(firstCtx, unresolvedMagnet)
		firstResult <- err
	}()

	select {
	case <-sourceStarted:
	case err := <-firstResult:
		require.NoError(t, err)
		t.Fatal("metadata request completed before reaching its source")
	case <-time.After(5 * time.Second):
		t.Fatal("metadata request did not reach its source")
	}

	otherCtx, cancelOther := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancelOther()

	torrent, err := service.DownloadAndSaveFromMagnet(otherCtx, localMagnet)
	require.NoError(t, err)

	deleted, err := service.DeleteTorrentByInfoHash(otherCtx, torrent.InfoHash)
	require.NoError(t, err)
	require.True(t, deleted)

	waiterCtx, cancelWaiter := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancelWaiter()

	_, err = service.DownloadAndSaveFromMagnet(waiterCtx, unresolvedMagnet)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	select {
	case err = <-firstResult:
		t.Fatalf("first request finished while its metadata source was blocked: %v", err)
	default:
	}

	cancelFirst()
	require.ErrorIs(t, <-firstResult, context.Canceled)
}

func TestClosedResolvedTorrentCannotReturnAfterDeletion(t *testing.T) {
	t.Parallel()

	magnet, _ := makeLocalMagnet(t)
	service, _ := newTestService(t, t.TempDir(), t.TempDir())

	torrent, err := service.DownloadAndSaveFromMagnet(t.Context(), magnet)
	require.NoError(t, err)

	deleted, err := service.DeleteTorrentByInfoHash(t.Context(), torrent.InfoHash)
	require.NoError(t, err)
	require.True(t, deleted)

	alternateHash := metainfo.HashBytes([]byte("alternate identity fixture"))
	resolved, err := service.registerResolvedTorrent(t.Context(), alternateHash, torrent.Obj)
	require.ErrorContains(t, err, "resolved torrent is closed")
	require.Nil(t, resolved)
	require.Empty(t, service.ListOpenTorrents())
	require.NoFileExists(t, service.metadataPath(torrent.InfoHash))
}

func requireTorrentCompleted(t *testing.T, service *Service, infoHash metainfo.Hash) {
	t.Helper()

	require.Eventually(t, func() bool {
		entity, ok := service.GetTorrentByInfoHash(infoHash)

		return ok && entity.Completed
	}, 8*time.Second, 25*time.Millisecond)
}
