package torrentsupplier_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

func TestStatsChannelStopsWithoutAConsumer(t *testing.T) {
	t.Parallel()

	config := torrent.NewDefaultClientConfig()
	config.SetListenAddr(net.JoinHostPort("localhost", "0"))
	config.NoDHT = true
	config.NoDefaultPortForwarding = true
	config.DisableTrackers = true
	config.DisableUTP = true
	config.DisableIPv6 = true

	supplier, err := torrentsupplier.NewSupplier(config, t.TempDir())
	require.NoError(t, err)

	t.Cleanup(func() { require.NoError(t, supplier.Close()) })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	stats := supplier.StatsChan(ctx, time.Minute)

	time.Sleep(1200 * time.Millisecond)
	cancel()
	time.Sleep(50 * time.Millisecond)

	select {
	case _, ok := <-stats:
		require.False(t, ok)
	case <-time.After(time.Second):
		t.Fatal("statistics channel did not close")
	}
}
