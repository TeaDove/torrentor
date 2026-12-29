package webapi

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func TestSegmentPacingSharesOneBudget(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var app Presentation

		app.LimitHLS(t.Context(), t.TempDir(), 8)

		start := time.Now()

		var group sync.WaitGroup

		for range 8 {
			group.Go(func() {
				err := app.segmentStats.files.wait(segmentChunk)
				if err != nil {
					t.Error(err)
				}
			})
		}

		group.Wait()
		require.Equal(t, 4*segmentChunk*time.Microsecond, time.Since(start))
	})
}

func TestSegmentRangeKeepsHeadersAndPacesOnlyMedia(t *testing.T) {
	t.Parallel()

	const (
		first = 32769
		last  = 98304
	)

	root := t.TempDir()
	data := bytes.Repeat([]byte("segment data"), 10000)

	var charged atomic.Int64

	stats := segmentStats{files: &segmentFiles{
		root: root,
		wait: func(n int) error {
			charged.Add(int64(n))

			return nil
		},
	}}

	app := fiber.New()
	app.Get("/:name", func(c fiber.Ctx) error {
		return stats.sendAsset(c, filepath.Join(root, c.Params("name")))
	})

	for _, name := range []string{"master.m3u8", "segment-video-000012.m4s", "segment-audio-1-000012.m4s"} {
		err := os.WriteFile(filepath.Join(root, name), data, 0600)
		require.NoError(t, err)

		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/"+name, nil)
		request.Header.Set("Range", "bytes=32769-98304")
		charged.Store(0)

		response, err := app.Test(request)
		require.NoError(t, err)

		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusPartialContent, response.StatusCode)
		require.Equal(t, "bytes 32769-98304/120000", response.Header.Get("Content-Range"))
		require.Equal(t, data[first:last+1], body)

		if filepath.Ext(name) == ".m4s" {
			require.GreaterOrEqual(t, charged.Load(), int64(len(body)))
		} else {
			require.Zero(t, charged.Load())
		}
	}
}
