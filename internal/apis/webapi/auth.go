package webapi

import (
	"encoding/json"
	"mime"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/services/authservice"
)

type loginRequest struct {
	Nickname string `json:"nickname"`
	Password string `json:"password"`
}

type preferencesRequest struct {
	Theme            string `json:"theme"`
	ShowServiceStats *bool  `json:"showServiceStats"`
}

const (
	noStore             = "no-store"
	loginPath           = "login"
	authFailureLog      = "authentication.operation.failed"
	expiredCookieMaxAge = -1
)

type sessionProfileKey struct{}

func (r *Presentation) login(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, noStore)

	contentType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err == nil && contentType == fiber.MIMEApplicationForm {
		return r.loginForm(c)
	}

	request, err := readAuthJSON[loginRequest](c)
	if err != nil {
		return err
	}

	profile, err := r.startSession(c, request)
	if err != nil {
		return err
	}

	return c.JSON(profile)
}

func (r *Presentation) startSession(c fiber.Ctx, request loginRequest) (authservice.Profile, error) {
	session, err := r.authService.Login(
		c.Context(), request.Nickname, request.Password, c.Cookies(r.sessionCookieName()),
	)

	switch {
	case errors.Is(err, authservice.ErrInvalidCredentials):
		return authservice.Profile{}, fiber.NewError(
			fiber.StatusUnauthorized,
			authservice.ErrInvalidCredentials.Error(),
		)
	case errors.Is(err, authservice.ErrInvalidNickname):
		return authservice.Profile{}, fiber.NewError(fiber.StatusBadRequest, authservice.ErrInvalidNickname.Error())
	case err != nil:
		return authservice.Profile{}, authenticationFailure(c, err)
	}

	r.endSessionRooms(c)
	r.setSessionCookie(c, session.Token, session.ExpiresAt, int(time.Until(session.ExpiresAt).Seconds()))

	return session.Profile, nil
}

func (r *Presentation) logout(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, noStore)

	err := r.authService.Logout(c.Context(), c.Cookies(r.sessionCookieName()))
	if err != nil {
		return authenticationFailure(c, err)
	}

	r.endSessionRooms(c)
	r.setSessionCookie(c, "", time.Unix(1, 0), expiredCookieMaxAge)

	return c.SendStatus(fiber.StatusNoContent)
}

func (*Presentation) sessionProfile(c fiber.Ctx) error {
	return c.JSON(fiber.Locals[authservice.Profile](c, sessionProfileKey{}))
}

func (r *Presentation) updatePreferences(c fiber.Ctx) error {
	request, err := readAuthJSON[preferencesRequest](c)
	if err != nil {
		return err
	}

	if request.ShowServiceStats == nil {
		return fiber.NewError(fiber.StatusBadRequest, "showServiceStats must be a boolean")
	}

	current := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	profile, err := r.authService.UpdatePreferences(c.Context(), current.Nickname, authservice.Preferences{
		Theme:            request.Theme,
		ShowServiceStats: *request.ShowServiceStats,
	})
	if errors.Is(err, authservice.ErrInvalidPreferences) {
		return fiber.NewError(fiber.StatusBadRequest, authservice.ErrInvalidPreferences.Error())
	}

	if err != nil {
		return authenticationFailure(c, err)
	}

	return c.JSON(profile)
}

func readAuthJSON[Request any](c fiber.Ctx) (Request, error) {
	var request Request

	contentType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || contentType != fiber.MIMEApplicationJSON {
		return request, fiber.NewError(fiber.StatusUnsupportedMediaType, "send application/json")
	}

	err = json.Unmarshal(c.Body(), &request)
	if err != nil {
		return request, fiber.NewError(fiber.StatusBadRequest, "invalid JSON request")
	}

	return request, nil
}

func (r *Presentation) sessionCookieName() string {
	const name = "torrentor_session"

	switch {
	case !r.secureCookies:
		return name
	case r.basePath != "":
		return "__Secure-" + name
	default:
		return "__Host-" + name
	}
}

func (r *Presentation) setSessionCookie(c fiber.Ctx, token string, expiresAt time.Time, maxAge int) {
	c.Cookie(&fiber.Cookie{
		Name:     r.sessionCookieName(),
		Value:    token,
		Path:     r.basePath + "/",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HTTPOnly: true,
		Secure:   r.secureCookies,
		SameSite: fiber.CookieSameSiteStrictMode,
	})
}

func authenticationFailure(c fiber.Ctx, err error) error {
	zerolog.Ctx(c.Context()).Error().Err(err).Msg(authFailureLog)

	return fiber.ErrInternalServerError
}

func (r *Presentation) updateSubtitleSize(c fiber.Ctx) error {
	type subtitleSizeRequest struct {
		Size string `json:"size"`
	}

	request, err := readAuthJSON[subtitleSizeRequest](c)
	if err != nil {
		return errors.WithStack(err)
	}

	current := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	err = r.authService.UpdateSubtitleSize(c.Context(), current.Nickname, request.Size)
	if errors.Is(err, authservice.ErrInvalidSubtitleSize) {
		return fiber.NewError(fiber.StatusBadRequest, authservice.ErrInvalidSubtitleSize.Error())
	}

	if err != nil {
		return authenticationFailure(c, err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}
