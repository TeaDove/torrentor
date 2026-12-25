package webapi_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWatchRoomRequiresSession(t *testing.T) {
	t.Parallel()

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
	page := exchange(t, app, http.MethodGet, "/rooms/abc", "", nil)
	require.Equal(t, http.StatusSeeOther, page.StatusCode)
	require.Equal(t, "/login?next=rooms%2Fabc", page.Header.Get("Location"))

	for path, method := range map[string]string{
		"/api/rooms":        http.MethodGet,
		"/rooms/abc/join":   http.MethodPost,
		"/rooms/abc/sync":   http.MethodGet,
		"/rooms/abc/access": http.MethodGet,
		"/rooms/abc/state":  http.MethodPut,
		"/rooms/abc/video":  http.MethodPut,
		"/rooms/abc":        http.MethodDelete,
	} {
		response := exchange(t, app, method, path, "", nil)
		require.Equal(t, http.StatusUnauthorized, response.StatusCode, path)
	}
}

func TestRoomListWithNoViewers(t *testing.T) {
	t.Parallel()

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "/app")
	cookie := signIn(t, app, "/app", "Viewer", fixturePassword)
	response := exchange(t, app, http.MethodGet, "/app/api/rooms", "", cookie)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "no-store", response.Header.Get("Cache-Control"))

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.JSONEq(t, "[]", string(body))
}
