package webapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func TestTVDetection(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		agent string
		tv    bool
	}{
		{"SmartTV/7.0 (NetCast) Android", true},
		{"Mozilla/5.0 (Web0S; Linux/SmartTV) Chrome/38.0 Safari/537.36", true},
		{"webOS SmartTV", true},
		{"Mozilla/5.0 (Web0S; Linux/SmartTV) Chrome/120.0", false},
		{"Mozilla/5.0 Chrome/120.0", false},
	} {
		t.Run(test.agent, func(t *testing.T) {
			t.Parallel()

			app := fiber.New()
			app.Get("/", func(c fiber.Ctx) error { return c.SendString(tvClass(c)) })

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			req.Header.Set("User-Agent", test.agent)
			response, err := app.Test(req)
			require.NoError(t, err)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			require.Equal(t, test.tv, string(body) == "tv")
		})
	}
}

func TestTVCache(t *testing.T) {
	t.Parallel()

	cache := newTVCache()

	var calls atomic.Int32

	var group sync.WaitGroup

	results := make(chan string, 10)
	for range cap(results) {
		group.Go(func() {
			data, err := cache.load(t.Context(), "same", func(context.Context) ([]byte, error) {
				calls.Add(1)
				return []byte("first"), nil
			})
			if err != nil {
				t.Error(err)
			}
			results <- string(data)
		})
	}

	group.Wait()
	close(results)

	for result := range results {
		require.Equal(t, "first", result)
	}

	require.EqualValues(t, 1, calls.Load())
	_, err := cache.load(t.Context(), "other", func(context.Context) ([]byte, error) {
		return nil, errors.New("interrupted")
	})
	require.Error(t, err)
	data, err := cache.load(t.Context(), "other", func(context.Context) ([]byte, error) {
		return []byte("second"), nil
	})
	require.NoError(t, err)
	require.Equal(t, "second", string(data))
}

func TestTVByteRange(t *testing.T) {
	t.Parallel()

	stats := segmentStats{}
	app := fiber.New()
	app.Get("/", func(c fiber.Ctx) error { return stats.sendTS(c, []byte("abcdefgh")) })

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set("Range", "bytes=1-3")
	response, err := app.Test(req)
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusPartialContent, response.StatusCode)
	require.Equal(t, "video/mp2t", response.Header.Get("Content-Type"))
	require.Equal(t, "bytes 1-3/8", response.Header.Get("Content-Range"))
	require.Equal(t, "bcd", string(body))
}
