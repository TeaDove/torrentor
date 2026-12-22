package webapi_test

import (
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
		"/rooms/abc/join":   http.MethodPost,
		"/rooms/abc/sync":   http.MethodGet,
		"/rooms/abc/access": http.MethodGet,
		"/rooms/abc/state":  http.MethodPut,
		"/rooms/abc":        http.MethodDelete,
	} {
		response := exchange(t, app, method, path, "", nil)
		require.Equal(t, http.StatusUnauthorized, response.StatusCode, path)
	}
}
