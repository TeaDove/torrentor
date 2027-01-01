package webapi_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSegmentSocketRequiresSessionAndOrigin(t *testing.T) {
	t.Parallel()

	const endpoint = "/api/torrents/0000000000000000000000000000000000000000/files/file/playback/segments"

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
	response := exchange(t, app, http.MethodGet, endpoint, "", nil)
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)

	cookie := signIn(t, app, "", "Viewer", fixturePassword)
	response = exchange(t, app, http.MethodGet, endpoint, "", cookie)

	require.Equal(t, http.StatusForbidden, response.StatusCode)
}

func TestTVStreamsRequireSession(t *testing.T) {
	t.Parallel()

	const endpoint = "/api/torrents/0000000000000000000000000000000000000000/files/file/playback/tv/original/original/1/"

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "/torrentor")

	for _, asset := range []string{"index.m3u8", "0.ts"} {
		response := exchange(t, app, http.MethodGet, "/torrentor"+endpoint+asset, "", nil)
		require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	}
}
