package webapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func submitForm(t *testing.T, app *fiber.App, target, body, source string, cookie *http.Cookie) *http.Response {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("User-Agent", "NetCast SmartTV")

	switch source {
	case "origin":
		req.Header.Set("Origin", "https://"+req.Host)
	case "referrer":
		req.Header.Set("Referer", "https://"+req.Host+"/torrentor/login")
	case "foreign":
		req.Header.Set("Referer", "https://other."+req.Host+"/")
	}

	if cookie != nil {
		req.AddCookie(cookie)
	}

	response, err := app.Test(req)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, response.Body.Close()) })

	return response
}

func TestFormLoginAndSignOut(t *testing.T) {
	t.Parallel()

	const (
		mount    = "/torrentor"
		password = "fixture + & passphrase"
		next     = "torrents/0000000000000000000000000000000000000000/watch/Ab-_=="
	)

	app := newAuthApp(t, t.TempDir(), password, true, mount)
	body := url.Values{"nickname": {"TV Viewer"}, "password": {password}, "next": {next}}
	response := submitForm(t, app, mount+"/api/login", body.Encode(), "referrer", nil)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	require.Equal(t, mount+"/"+next, response.Header.Get("Location"))
	require.Equal(t, "no-store", response.Header.Get("Cache-Control"))
	require.Len(t, response.Cookies(), 1)

	cookie := response.Cookies()[0]
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, mount+"/", cookie.Path)
	require.Equal(t, http.StatusOK, exchange(t, app, http.MethodGet, mount+"/api/session", "", cookie).StatusCode)

	response = submitForm(t, app, mount+"/logout", "", "origin", cookie)
	require.Equal(t, http.StatusSeeOther, response.StatusCode)
	require.Equal(t, mount+"/login", response.Header.Get("Location"))

	response = exchange(t, app, http.MethodGet, mount+"/api/session", "", cookie)
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
}

func TestLoginFormValidation(t *testing.T) {
	t.Parallel()

	const valid = "nickname=Viewer&password=fixture"

	cases := []struct {
		name, source, body string
		status             int
	}{
		{"wrong password", "origin", "nickname=Viewer&password=not-the-password", http.StatusUnauthorized},
		{"missing nickname", "origin", "password=fixture", http.StatusBadRequest},
		{"invalid encoding", "origin", valid + "&next=%", http.StatusBadRequest},
		{"invalid nickname", "origin", "nickname=%3C&password=fixture", http.StatusBadRequest},
		{"duplicate password", "origin", valid + "&password=fixture", http.StatusBadRequest},
		{"foreign referrer", "foreign", valid, http.StatusForbidden},
		{"no origin information", "", valid, http.StatusForbidden},
		{"unsafe redirect", "origin", valid + "&next=%2F%2Fother", http.StatusSeeOther},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(tt *testing.T) {
			tt.Parallel()

			app := newAuthApp(tt, tt.TempDir(), "fixture", false, "")
			response := submitForm(tt, app, "/api/login", tc.body, tc.source, nil)
			require.Equal(tt, tc.status, response.StatusCode)

			if tc.status == http.StatusSeeOther {
				require.Equal(tt, "/", response.Header.Get("Location"))

				return
			}

			require.Empty(tt, response.Cookies())

			if tc.status != http.StatusForbidden {
				body, err := io.ReadAll(response.Body)
				require.NoError(tt, err)
				require.Contains(tt, response.Header.Get("Content-Type"), "text/html")
				require.Contains(tt, string(body), `id="login-form"`)
				require.NotContains(tt, string(body), "not-the-password")
			}
		})
	}
}

func TestTVLoginPagePreservesLocalRoutes(t *testing.T) {
	t.Parallel()

	const next = "torrents/0000000000000000000000000000000000000000/watch/Ab-_=="

	app := newAuthApp(t, t.TempDir(), fixturePassword, true, "/torrentor")
	target := "/torrentor/login?next=" + url.QueryEscape(next)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	request.Header.Set("User-Agent", "NetCast SmartTV")

	response, err := app.Test(request)
	require.NoError(t, err)
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Contains(t, string(body), `class="tv"`)
	require.Contains(t, string(body), `method="post" action="api/login"`)
	require.Contains(t, string(body), `name="next" value="`+next+`"`)
}
