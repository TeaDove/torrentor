package torrentorservice

import (
	"bytes"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/dto"
)

func TestPauseAndPrioritySurviveRestart(t *testing.T) {
	t.Parallel()

	const (
		first  = "first.bin"
		second = "second.bin"
	)

	magnet, peer := makePriorityFixture(t, first, second)
	dataDir, unpackDir := t.TempDir(), t.TempDir()
	service, stop := newTestService(t, dataDir, unpackDir)
	ctx := t.Context()

	require.NoError(t, service.SetAllPaused(ctx, true))

	initial, err := service.DownloadAndSaveFromMagnet(ctx, magnet)
	require.NoError(t, err)
	require.True(t, initial.DownloadPaused)

	hash := initial.InfoHash
	pathHash := initial.FilePathMap[first].PathHash

	require.NoError(t, service.SetTorrentPaused(ctx, hash, true))
	require.NoError(t, service.SetFilePriority(ctx, hash, pathHash, true))
	stop()

	restored, _ := newTestService(t, dataDir, unpackDir)
	require.NoError(t, restored.restartDownloadForAllTorrents(ctx))

	stats, _ := restored.Stats()
	require.True(t, stats.DownloadsPaused)

	saved, ok := restored.GetTorrentByInfoHash(hash)
	require.True(t, ok)
	require.True(t, saved.Paused)
	require.True(t, saved.DownloadPaused)
	require.True(t, saved.FilePathMap[first].Priority)
	require.True(t, saved.FilePathMap[second].Queued)

	preferred := saved.FilePathMap[first].Obj
	regular := saved.FilePathMap[second].Obj

	require.Equal(t, torrent.PiecePriorityNormal, preferred.Priority())
	require.Equal(t, torrent.PiecePriorityNone, regular.Priority())
	saved.Obj.AddPeers([]torrent.PeerInfo{peer})

	require.NoError(t, restored.SetAllPaused(ctx, false))
	require.Never(t, func() bool {
		return preferred.BytesCompleted() != 0 || regular.BytesCompleted() != 0
	}, 250*time.Millisecond, 20*time.Millisecond)

	stillPaused, ok := restored.GetTorrentByInfoHash(hash)
	require.True(t, ok)
	require.True(t, stillPaused.DownloadPaused)

	require.NoError(t, restored.SetTorrentPaused(ctx, hash, false))
	requirePrioritizedTransfer(t, preferred, regular)
	requireTorrentCompleted(t, restored, hash)

	finished, ok := restored.GetTorrentByInfoHash(hash)
	require.True(t, ok)
	require.False(t, finished.DownloadPaused)
	require.False(t, finished.FilePathMap[second].Queued)
	require.Equal(t, torrent.PiecePriorityNormal, regular.Priority())
}

func makePriorityFixture(t *testing.T, first, second string) (string, torrent.PeerInfo) {
	t.Helper()

	const pieceSize = 16 * 1024

	config := localClientConfig()
	config.Seed = true
	config.DataDir = t.TempDir()
	folder := filepath.Join(config.DataDir, "ordered-fixture")

	require.NoError(t, os.Mkdir(folder, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, first), bytes.Repeat([]byte{1}, 4*pieceSize), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, second), bytes.Repeat([]byte{2}, 4*pieceSize), 0o600))

	info := metainfo.Info{PieceLength: pieceSize}

	err := info.BuildFromFilePath(folder)
	require.NoError(t, err)

	magnet, address, _ := seedLocalFixture(t, config, info)

	return magnet, torrent.PeerInfo{Addr: address}
}

func requirePrioritizedTransfer(t *testing.T, preferred, regular *torrent.File) {
	t.Helper()

	var transferredOutOfOrder atomic.Bool

	require.Eventually(t, func() bool {
		if fileVerified(preferred) {
			return true
		}

		transferredOutOfOrder.Store(regular.BytesCompleted() != 0)

		return transferredOutOfOrder.Load()
	}, 8*time.Second, 10*time.Millisecond)
	require.False(t, transferredOutOfOrder.Load())
}

func TestDownloadProgressUsesSampledBytes(t *testing.T) {
	t.Parallel()

	initial := dto.DownloadProgress{BytesDownloaded: 20}
	active := measureProgress(initial, 40, 100, 2*time.Second, true)
	require.InDelta(t, 40.0, active.Percent, 0.0001)
	require.InDelta(t, 10.0, active.BytesPerSecond, 0.0001)
	require.NotNil(t, active.ETASeconds)
	require.InDelta(t, 6.0, *active.ETASeconds, 0.0001)

	paused := measureProgress(active, 50, 100, 2*time.Second, false)
	require.Zero(t, paused.BytesPerSecond)
	require.Nil(t, paused.ETASeconds)

	finished := measureProgress(paused, 100, 100, 2*time.Second, true)
	require.InDelta(t, 100.0, finished.Percent, 0.0001)
	require.Zero(t, finished.BytesPerSecond)
	require.NotNil(t, finished.ETASeconds)
	require.Zero(t, *finished.ETASeconds)
}
