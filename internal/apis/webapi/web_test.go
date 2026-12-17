package webapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWebRoutes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		path        string
		status      int
		contentType string
		policy      string
		body        string
	}{
		{
			name:        "home",
			path:        "/",
			status:      http.StatusOK,
			contentType: "text/html",
			body:        "<title>Torrentor</title>",
		},
		{
			name:        "torrent detail",
			path:        "/torrents/0000000000000000000000000000000000000000",
			status:      http.StatusOK,
			contentType: "text/html",
			body:        "<title>Torrentor</title>",
		},
		{
			name:        "stylesheet",
			path:        "/assets/torrentor.css",
			status:      http.StatusOK,
			contentType: "text/css",
			body:        "color-scheme: light",
		},
		{
			name:        "script",
			path:        "/assets/torrentor.js",
			status:      http.StatusOK,
			contentType: "text/javascript",
			body:        "function startHome()",
		},
		{
			name:        "invalid file request",
			path:        "/api/torrents/not-a-hash/files/fixture",
			status:      http.StatusUnprocessableEntity,
			contentType: "application/json",
			policy:      "sandbox",
			body:        "failed to get info hash",
		},
		{
			name:        "missing API route",
			path:        "/api/missing",
			status:      http.StatusNotFound,
			contentType: "application/json",
			body:        "Not Found",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
			cookie := signIn(t, app, "", "Viewer", fixturePassword)
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCase.path, nil)
			request.AddCookie(cookie)
			response, err := app.Test(request)
			require.NoError(t, err)

			body, err := io.ReadAll(response.Body)
			require.NoError(t, response.Body.Close())
			require.NoError(t, err)

			require.Equal(t, testCase.status, response.StatusCode)
			require.Equal(t, testCase.policy, response.Header.Get("Content-Security-Policy"))
			require.Contains(t, response.Header.Get("Content-Type"), testCase.contentType)
			require.Contains(t, string(body), testCase.body)
		})
	}
}
