package webapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"github.com/teadove/torrentor/internal/apis/webapi"
	"github.com/teadove/torrentor/internal/services/authservice"
)

const fixturePassword = "fixture-only shared passphrase"

func TestAccessRequiresSession(t *testing.T) {
	t.Parallel()

	const torrent = "/torrents/0000000000000000000000000000000000000000"

	testCases := []struct {
		name, path, location string
		method               string
		status               int
	}{
		{name: "home", path: "/", location: "/login", method: http.MethodGet, status: http.StatusSeeOther},
		{
			name:     "deep link",
			path:     torrent,
			location: "/login?next=torrents%2F0000000000000000000000000000000000000000",
			method:   http.MethodGet,
			status:   http.StatusSeeOther,
		},
		{name: "health", path: "/healthz", method: http.MethodGet, status: http.StatusNoContent},
		{name: "stats", path: "/api/stats", method: http.MethodGet, status: http.StatusUnauthorized},
		{name: "list", path: "/api/torrents", method: http.MethodGet, status: http.StatusUnauthorized},
		{name: "download", path: "/api/torrents/download", method: http.MethodPost, status: http.StatusUnauthorized},
		{name: "delete", path: "/api" + torrent, method: http.MethodDelete, status: http.StatusUnauthorized},
		{name: "file", path: "/api" + torrent + "/files/file", method: http.MethodGet, status: http.StatusUnauthorized},
		{name: "archive", path: "/api" + torrent + "/archive", method: http.MethodGet, status: http.StatusUnauthorized},
		{
			name:   "playback asset",
			path:   "/api" + torrent + "/files/file/playback/media/master.m3u8",
			method: http.MethodGet,
			status: http.StatusUnauthorized,
		},
		{name: "profile", path: "/api/session", method: http.MethodGet, status: http.StatusUnauthorized},
		{name: "settings", path: "/api/settings", method: http.MethodPut, status: http.StatusUnauthorized},
		{name: "history", path: "/api/watch-history", method: http.MethodGet, status: http.StatusUnauthorized},
		{
			name:   "watch progress",
			path:   "/api" + torrent + "/files/file/watch-progress",
			method: http.MethodPut,
			status: http.StatusUnauthorized,
		},
		{name: "pause all", path: "/api/downloads/pause", method: http.MethodPut, status: http.StatusUnauthorized},
		{name: "pause torrent", path: "/api" + torrent + "/pause", method: http.MethodPut, status: http.StatusUnauthorized},
		{
			name:   "file priority",
			path:   "/api" + torrent + "/files/file/priority",
			method: http.MethodPut,
			status: http.StatusUnauthorized,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
			response := exchange(t, app, testCase.method, testCase.path, "", nil)

			require.Equal(t, testCase.status, response.StatusCode)
			require.Equal(t, testCase.location, response.Header.Get("Location"))
		})
	}
}

func TestMountedSessionUsesSecureScopedCookie(t *testing.T) {
	t.Parallel()

	const mount = "/torrentor"

	app := newAuthApp(t, t.TempDir(), fixturePassword, true, mount)
	cookie := signIn(t, app, mount, "Viewer", fixturePassword)

	require.Equal(t, "__Secure-torrentor_session", cookie.Name)
	require.Equal(t, mount+"/", cookie.Path)
	require.Empty(t, cookie.Domain)
	require.True(t, cookie.Secure)
	require.True(t, cookie.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Positive(t, cookie.MaxAge)

	response := exchange(t, app, http.MethodGet, mount, "", cookie)
	require.Equal(t, http.StatusPermanentRedirect, response.StatusCode)
	require.Equal(t, mount+"/", response.Header.Get("Location"))

	response = exchange(t, app, http.MethodGet, mount+"/", "", cookie)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "no-store", response.Header.Get("Cache-Control"))

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), `<base href="/torrentor/">`)
	require.Contains(t, string(body), `src="assets/account.js"`)

	response = exchange(t, app, http.MethodGet, "/api/session", "", cookie)
	require.Equal(t, http.StatusNotFound, response.StatusCode)

	response = exchange(t, app, http.MethodGet, "/healthz", "", nil)
	require.Equal(t, http.StatusNoContent, response.StatusCode)

	response = exchange(t, app, http.MethodGet, mount+"/assets/login.js", "", nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
}

func TestProfilePreferencesAndSignOut(t *testing.T) {
	t.Parallel()

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
	first := signIn(t, app, "", "Mi\u0301na", fixturePassword)

	settings := exchange(t, app, http.MethodPut, "/api/settings", `{"theme":"gruvbox","showServiceStats":false}`, first)
	require.Equal(t, http.StatusOK, settings.StatusCode)

	sameProfile := signIn(t, app, "", "  mína ", fixturePassword)
	profile := getProfile(t, app, sameProfile)
	require.Equal(t, "Mína", profile.Nickname)
	require.Equal(t, "gruvbox", profile.Theme)
	require.False(t, profile.ShowServiceStats)

	otherProfile := signIn(t, app, "", "Viewer", fixturePassword)
	profile = getProfile(t, app, otherProfile)
	require.Equal(t, "gruvbox", profile.Theme)
	require.True(t, profile.ShowServiceStats)

	response := exchange(t, app, http.MethodPost, "/api/logout", "", sameProfile)
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Len(t, response.Cookies(), 1)
	require.Negative(t, response.Cookies()[0].MaxAge)

	response = exchange(t, app, http.MethodGet, "/api/session", "", sameProfile)
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	require.Equal(t, "gruvbox", getProfile(t, app, first).Theme)
}

func TestSettingsSurvivePasswordRotation(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	app := newAuthApp(t, directory, fixturePassword, false, "")
	cookie := signIn(t, app, "", "Viewer", fixturePassword)
	response := exchange(t, app, http.MethodPut, "/api/settings", `{"theme":"light","showServiceStats":false}`, cookie)
	require.Equal(t, http.StatusOK, response.StatusCode)

	restarted := newAuthApp(t, directory, fixturePassword, false, "")
	require.Equal(t, "light", getProfile(t, restarted, cookie).Theme)

	const rotatedPassword = "rotated fixture passphrase"

	rotated := newAuthApp(t, directory, rotatedPassword, false, "")
	response = exchange(t, rotated, http.MethodGet, "/api/session", "", cookie)
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)

	newCookie := signIn(t, rotated, "", "Viewer", rotatedPassword)
	profile := getProfile(t, rotated, newCookie)
	require.Equal(t, "light", profile.Theme)
	require.False(t, profile.ShowServiceStats)
}

func TestCrossOriginMutationIsDenied(t *testing.T) {
	t.Parallel()

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
	cookie := signIn(t, app, "", "Viewer", fixturePassword)

	testCases := []struct {
		name, path, method, origin, site string
	}{
		{name: "login", path: "/api/login", method: http.MethodPost, origin: "http://different.invalid"},
		{name: "logout", path: "/api/logout", method: http.MethodPost, site: "same-site"},
		{name: "settings", path: "/api/settings", method: http.MethodPut, origin: "https://different.invalid"},
		{name: "torrent", path: "/api/torrents/download", method: http.MethodPost, site: "cross-site"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			request := httptest.NewRequestWithContext(t.Context(), testCase.method, testCase.path, nil)
			request.AddCookie(cookie)
			request.Header.Set("Origin", testCase.origin)
			request.Header.Set("Sec-Fetch-Site", testCase.site)

			response, err := app.Test(request)
			require.NoError(t, err)
			defer response.Body.Close()

			require.Equal(t, http.StatusForbidden, response.StatusCode)
		})
	}

	require.Equal(t, "Viewer", getProfile(t, app, cookie).Nickname)
}

func TestIncorrectPasswordDoesNotStartSession(t *testing.T) {
	t.Parallel()

	app := newAuthApp(t, t.TempDir(), fixturePassword, false, "")
	response := exchange(t, app, http.MethodPost, "/api/login", `{"nickname":"Viewer","password":"incorrect"}`, nil)

	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	require.Empty(t, response.Cookies())
}

func newAuthApp(t *testing.T, dataDir, password string, secureCookies bool, basePath string) *fiber.App {
	t.Helper()

	auth, err := authservice.New(t.Context(), dataDir, password)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, auth.Close()) })

	return webapi.NewPresentation(nil, auth, secureCookies, basePath).BuildApp(t.Context())
}

func exchange(t *testing.T, app *fiber.App, method, path, body string, cookie *http.Cookie) *http.Response {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}

	if cookie != nil {
		request.AddCookie(cookie)
	}

	response, err := app.Test(request)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, response.Body.Close()) })

	return response
}

func signIn(t *testing.T, app *fiber.App, mount, nickname, password string) *http.Cookie {
	t.Helper()

	body, err := json.Marshal(map[string]string{"nickname": nickname, "password": password})
	require.NoError(t, err)

	response := exchange(t, app, http.MethodPost, mount+"/api/login", string(body), nil)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Len(t, response.Cookies(), 1)

	return response.Cookies()[0]
}

func getProfile(t *testing.T, app *fiber.App, cookie *http.Cookie) authservice.Profile {
	t.Helper()

	response := exchange(t, app, http.MethodGet, "/api/session", "", cookie)
	require.Equal(t, http.StatusOK, response.StatusCode)

	var profile authservice.Profile

	err := json.NewDecoder(response.Body).Decode(&profile)
	require.NoError(t, err)

	return profile
}
