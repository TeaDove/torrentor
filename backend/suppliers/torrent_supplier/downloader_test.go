package torrent_supplier

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewSupplier(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	supplier, err := NewSupplier(ctx, t.TempDir())
	require.NoError(t, err)

	require.NoError(t, supplier.Close(ctx))
}
