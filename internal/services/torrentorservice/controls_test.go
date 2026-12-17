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

func TestSeedingPauseIsIndependentAndSurvivesRestart(t *testing.T) {
	t.Parallel()

	magnet, stopSource := makeLocalMagnet(t)
	dataDir, unpackDir := t.TempDir(), t.TempDir()
	service, stop := newTestService(t, dataDir, unpackDir)
	ctx := t.Context()

	require.NoError(t, service.SetAllSeedingPaused(ctx, true))

	initial, err := service.DownloadAndSaveFromMagnet(ctx, magnet)
	require.NoError(t, err)
	require.False(t, initial.DownloadPaused)
	require.True(t, initial.UploadPaused)
	require.False(t, initial.Obj.Seeding())
	requireTorrentCompleted(t, service, initial.InfoHash)
	stopSource()

	require.NoError(t, service.SetTorrentSeedingPaused(ctx, initial.InfoHash, true))
	stop()

	restored, _ := newTestService(t, dataDir, unpackDir)
	require.NoError(t, restored.restartDownloadForAllTorrents(ctx))

	stats, _ := restored.Stats()
	require.True(t, stats.UploadsPaused)

	require.NoError(t, restored.SetAllPaused(ctx, true))
	require.NoError(t, restored.SetAllSeedingPaused(ctx, false))

	paused, found := restored.GetTorrentByInfoHash(initial.InfoHash)
	require.True(t, found)
	require.True(t, paused.UploadPaused)
	require.True(t, paused.DownloadPaused)
	require.False(t, paused.Obj.Seeding())

	require.NoError(t, restored.SetTorrentSeedingPaused(ctx, initial.InfoHash, false))

	seeding, found := restored.GetTorrentByInfoHash(initial.InfoHash)
	require.True(t, found)
	require.False(t, seeding.UploadPaused)
	require.True(t, seeding.DownloadPaused)
	require.True(t, seeding.Obj.Seeding())
	requireTorrentCompleted(t, restored, initial.InfoHash)

	stats, _ = restored.Stats()
	require.Equal(t, 1, stats.SeedingCount)
	require.Zero(t, stats.DownloadingCount)

	config := localClientConfig()
	config.DataDir = t.TempDir()

	peer, err := torrent.NewClient(config)
	require.NoError(t, err)
	t.Cleanup(func() { require.Empty(t, peer.Close()) })

	metadata := seeding.Obj.Metainfo()
	receiving, err := peer.AddTorrent(&metadata)
	require.NoError(t, err)

	receiving.DownloadAll()
	seeding.Obj.AddPeers([]torrent.PeerInfo{{Addr: peer.ListenAddrs()[0]}})
	require.Eventually(t, func() bool {
		_, counters := restored.Stats()

		return counters.BytesWrittenData.Int64() >= int64(len(sampleData))
	}, 8*time.Second, 20*time.Millisecond)
}

func TestTransferRatesTrackBothDirections(t *testing.T) {
	t.Parallel()

	now := time.Now()
	initial := sampleTraffic(transferSample{}, now, 100, 40)
	next := sampleTraffic(initial, now.Add(2*time.Second), 300, 240)

	require.InDelta(t, 100, next.downloadRate, 0.0001)
	require.InDelta(t, 100, next.uploadRate, 0.0001)

	uploadOnly := sampleTraffic(next, now.Add(4*time.Second), 300, 280)
	require.Zero(t, uploadOnly.downloadRate)
	require.InDelta(t, 20, uploadOnly.uploadRate, 0.0001)
}
