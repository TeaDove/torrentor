package torrentorservice

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/dto"
)

func TestPreparedSizesServeSnapshotUntilBackgroundRefresh(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	hash := metainfo.Hash{1}
	file := &dto.FileEntity{PathHash: "file"}
	torrent := &dto.TorrentEntity{
		InfoHash:    hash,
		FileHashMap: map[string]*dto.FileEntity{file.PathHash: file},
	}
	path := filepath.Join(root, hash.String(), file.PathHash)
	err := os.MkdirAll(path, 0o700)
	require.NoError(t, err)

	content := []byte("prepared variant")
	err = os.WriteFile(filepath.Join(path, "segment.m4s"), content, 0o600)
	require.NoError(t, err)

	service := &Service{
		torrentDataDir: root,
		unpackDataDir:  root,
	}

	service.AddPreparedSizes(torrent)
	require.True(t, torrent.PreparedSizePending)
	require.Zero(t, torrent.PreparedSize)

	service.refreshPreparedUsage(t.Context())
	service.preparedUsage.measuredAt = time.Now().Add(-2 * preparedUsageInterval)

	err = os.WriteFile(filepath.Join(path, "segment.m4s"), append(content, content...), 0o600)
	require.NoError(t, err)

	service.AddPreparedSizes(torrent)
	require.False(t, torrent.PreparedSizePending)
	require.InDelta(t, len(content), float64(torrent.PreparedSize), 0)
	require.InDelta(t, float64(torrent.PreparedSize), float64(file.PreparedSize), 0)

	service.refreshPreparedUsage(t.Context())
	service.AddPreparedSizes(torrent)
	require.InDelta(t, 2*len(content), float64(torrent.PreparedSize), 0)
	require.InDelta(t, float64(torrent.PreparedSize), float64(file.PreparedSize), 0)
}
