package torrentorservice

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/stretchr/testify/require"
)

func TestTorrentArchiveStreamsCompletedFiles(t *testing.T) {
	t.Parallel()

	const folderName = "Archive fixture"

	files := map[string][]byte{
		"notes.txt":        []byte("torrent notes"),
		"nested/clip.bin":  bytes.Repeat([]byte{1, 2, 3}, 16*1024),
		"nested/empty.txt": {},
		"nested/файл.txt":  []byte("nested notes"),
		"other/notes.txt":  []byte("same basename, different path"),
	}
	config := localClientConfig()
	config.Seed = true
	config.DataDir = t.TempDir()
	folder := filepath.Join(config.DataDir, folderName)

	for path, content := range files {
		filename := filepath.Join(folder, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0o700))
		require.NoError(t, os.WriteFile(filename, content, 0o600))
	}

	info := metainfo.Info{PieceLength: 16 * 1024}
	require.NoError(t, info.BuildFromFilePath(folder))

	magnet, address, _ := seedLocalFixture(t, config, info)
	service, _ := newTestService(t, t.TempDir(), t.TempDir())
	ctx := t.Context()

	require.NoError(t, service.SetAllPaused(ctx, true))

	initial, err := service.DownloadAndSaveFromMagnet(ctx, magnet)
	require.NoError(t, err)

	_, _, err = service.OpenTorrentArchive(ctx, initial.InfoHash)
	require.ErrorIs(t, err, ErrArchiveIncomplete)

	initial.Obj.AddPeers([]torrent.PeerInfo{{Addr: address}})
	require.NoError(t, service.SetAllPaused(ctx, false))
	requireTorrentCompleted(t, service, initial.InfoHash)

	name, stream, err := service.OpenTorrentArchive(ctx, initial.InfoHash)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, stream.Close()) })
	require.Equal(t, folderName, name)

	_, err = service.DeleteTorrentByInfoHash(ctx, initial.InfoHash)
	require.ErrorIs(t, err, ErrArchiveInUse)

	assertArchiveContent(t, stream, files)

	_, canceledStream, err := service.OpenTorrentArchive(ctx, initial.InfoHash)
	require.NoError(t, err)
	require.NoError(t, canceledStream.Close())

	require.Eventually(t, func() bool {
		service.hashToTorrentMu.RLock()
		defer service.hashToTorrentMu.RUnlock()

		return service.hashToTorrent[initial.InfoHash].archives == 0
	}, time.Second, time.Millisecond)

	deleted, err := service.DeleteTorrentByInfoHash(ctx, initial.InfoHash)
	require.NoError(t, err)
	require.True(t, deleted)

	_, _, err = service.OpenTorrentArchive(ctx, initial.InfoHash)
	require.ErrorIs(t, err, ErrDownloadNotFound)
}

func assertArchiveContent(t *testing.T, stream io.Reader, files map[string][]byte) {
	t.Helper()

	content, err := io.ReadAll(stream)
	require.NoError(t, err)

	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	require.NoError(t, err)
	require.Len(t, archive.File, len(files))

	for _, entry := range archive.File {
		expected, ok := files[entry.Name]
		require.True(t, ok, entry.Name)

		file, err := entry.Open()
		require.NoError(t, err)

		data, err := io.ReadAll(file)
		require.NoError(t, err)
		require.NoError(t, file.Close())
		require.Equal(t, string(expected), string(data), entry.Name)
	}
}
