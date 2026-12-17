package webapi

import (
	"html"
	"net/url"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/services/authservice"
)

func (r *Presentation) requireSession(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, noStore)

	profile, err := r.authService.SessionProfile(c.Context(), c.Cookies(r.sessionCookieName()))
	if errors.Is(err, authservice.ErrInvalidSession) {
		return fiber.NewError(fiber.StatusUnauthorized, authservice.ErrInvalidSession.Error())
	}

	if err != nil {
		return authenticationFailure(c, err)
	}

	fiber.Locals(c, sessionProfileKey{}, profile)

	return c.Next()
}

func (r *Presentation) requirePage(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, noStore)

	baseURL := r.basePath + "/"
	if c.Path() == r.basePath {
		return c.Redirect().Status(fiber.StatusPermanentRedirect).To(baseURL)
	}

	profile, err := r.authService.SessionProfile(c.Context(), c.Cookies(r.sessionCookieName()))
	if errors.Is(err, authservice.ErrInvalidSession) {
		destination := baseURL + loginPath

		next := strings.TrimPrefix(c.Path(), baseURL)
		if next != "" {
			query := url.Values{"next": {next}}
			destination += "?" + query.Encode()
		}

		return c.Redirect().Status(fiber.StatusSeeOther).To(destination)
	}

	if err != nil {
		return authenticationFailure(c, err)
	}

	fiber.Locals(c, sessionProfileKey{}, profile)

	return c.Next()
}

func pageThemeAttribute(c fiber.Ctx) string {
	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})
	if profile.Theme == "" || profile.Theme == "system" {
		return ""
	}

	return " data-theme=\"" + html.EscapeString(profile.Theme) + "\""
}

func (r *Presentation) requireMutationOrigin(c fiber.Ctx) error {
	switch c.Method() {
	case fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete:
	default:
		return c.Next()
	}

	fetchSite := c.Get("Sec-Fetch-Site")
	if fetchSite != "" && fetchSite != "same-origin" {
		return fiber.ErrForbidden
	}

	origin := c.Get(fiber.HeaderOrigin)
	if origin != "" && !r.sameOrigin(c, origin) {
		return fiber.ErrForbidden
	}

	return c.Next()
}

func (r *Presentation) sameOrigin(c fiber.Ctx, value string) bool {
	origin, err := url.Parse(value)
	if err != nil || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}

	host := string(c.Request().URI().Host())
	if !strings.EqualFold(host, origin.Host) {
		return false
	}

	return origin.Scheme == "https" || (!r.secureCookies && origin.Scheme == "http")
}
