package torrentorservice

import (
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/go-co-op/gocron/v2"
	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/services/ffmpegservice"
	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

const sampleName = "sample.txt"
const sampleData = "synthetic torrent fixture"

func localClientConfig() *torrent.ClientConfig {
	config := torrent.NewDefaultClientConfig()
	config.SetListenAddr(net.JoinHostPort("localhost", "0"))
	config.NoDHT = true
	config.NoDefaultPortForwarding = true
	config.DisableTrackers = true
	config.DisableUTP = true
	config.DisableIPv6 = true

	return config
}

func makeLocalMagnet(t *testing.T) (string, func()) {
	t.Helper()

	config := localClientConfig()
	config.Seed = true
	config.DataDir = t.TempDir()

	path := filepath.Join(config.DataDir, sampleName)

	err := os.WriteFile(path, []byte(sampleData), 0o600)
	require.NoError(t, err)

	info := metainfo.Info{}
	err = info.BuildFromFilePath(path)
	require.NoError(t, err)

	magnet, _, stop := seedLocalFixture(t, config, info)

	return magnet, stop
}

func seedLocalFixture(t *testing.T, config *torrent.ClientConfig, info metainfo.Info) (string, net.Addr, func()) {
	t.Helper()

	infoBytes, err := bencode.Marshal(info)
	require.NoError(t, err)

	metadata := metainfo.MetaInfo{InfoBytes: infoBytes}

	seeder, err := torrent.NewClient(config)
	require.NoError(t, err)

	stop := sync.OnceFunc(func() { require.Empty(t, seeder.Close()) })
	t.Cleanup(stop)

	seedingTorrent, err := seeder.AddTorrent(&metadata)
	require.NoError(t, err)

	select {
	case <-seedingTorrent.Complete().On():
	case <-time.After(5 * time.Second):
		t.Fatal("local seed did not verify its payload")
	}

	magnet, err := metadata.MagnetV2()
	require.NoError(t, err)

	addresses := seeder.ListenAddrs()
	require.NotEmpty(t, addresses)

	magnet.Params.Set("x.pe", addresses[0].String())

	return magnet.String(), addresses[0], stop
}

func newTestService(t *testing.T, dataDir, unpackDir string) (*Service, func()) {
	t.Helper()

	err := os.MkdirAll(dataDir, 0o700)
	require.NoError(t, err)

	scheduler, err := gocron.NewScheduler()
	require.NoError(t, err)

	config := localClientConfig()
	config.Seed = true

	supplier, err := torrentsupplier.NewSupplier(config, dataDir)
	require.NoError(t, err)

	ffmpeg, err := ffmpegservice.NewService(t.Context())
	require.NoError(t, err)

	service, err := NewService(t.Context(), supplier, ffmpeg, scheduler, dataDir, unpackDir, time.Now())
	require.NoError(t, err)

	stop := sync.OnceFunc(func() {
		require.NoError(t, scheduler.Shutdown())
		service.Close()
		require.NoError(t, supplier.Close())
	})
	t.Cleanup(stop)

	return service, stop
}
