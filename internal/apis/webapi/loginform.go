package webapi

import (
	"html"
	"net/url"
	"regexp"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"
)

var loginDestination = regexp.MustCompile(
	"^(?:history/?|rooms/[a-zA-Z0-9]+|torrents/[a-f0-9]{40}(?:/watch/[a-zA-Z0-9_-]+={0,2})?/?)$",
)

func loginNext(next string) string {
	if !loginDestination.MatchString(next) {
		return ""
	}

	return next
}

func (r *Presentation) loginPage(c fiber.Ctx) error {
	return r.showLogin(c, loginNext(c.Query("next")), "")
}

func (r *Presentation) showLogin(c fiber.Ctx, next, message string) error {
	hidden := "hidden"
	if message != "" {
		hidden = ""
	}

	return sendHTML(c, r.renderHTML(loginHTML,
		"{{next}}", html.EscapeString(next),
		"{{feedback_hidden}}", hidden,
		"{{feedback}}", html.EscapeString(message),
		"{{login_class}}", tvClass(c),
	))
}

func (r *Presentation) trustedForm(c fiber.Ctx) bool {
	if c.Get(fiber.HeaderOrigin) != "" || c.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}

	referrer, err := url.Parse(c.Get(fiber.HeaderReferer))
	if err != nil || referrer.User != nil {
		return false
	}

	return r.sameOrigin(c, referrer.Scheme+"://"+referrer.Host)
}

func (r *Presentation) loginForm(c fiber.Ctx) error {
	if !r.trustedForm(c) {
		return fiber.ErrForbidden
	}

	fields, err := url.ParseQuery(string(c.Body()))
	if err != nil || len(fields["nickname"]) != 1 || len(fields["password"]) != 1 {
		c.Status(fiber.StatusBadRequest)

		return r.showLogin(c, "", "Enter your nickname and the shared password.")
	}

	next := loginNext(fields.Get("next"))
	request := loginRequest{Nickname: fields.Get("nickname"), Password: fields.Get("password")}

	_, err = r.startSession(c, request)
	if err != nil {
		var failure *fiber.Error
		if errors.As(err, &failure) &&
			(failure.Code == fiber.StatusBadRequest || failure.Code == fiber.StatusUnauthorized) {
			c.Status(failure.Code)

			if failure.Code == fiber.StatusUnauthorized {
				return r.showLogin(c, next, "The shared password is incorrect.")
			}

			return r.showLogin(c, next, failure.Message)
		}

		return errors.WithStack(err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To(r.basePath + "/" + next)
}

func (r *Presentation) logoutForm(c fiber.Ctx) error {
	if !r.trustedForm(c) {
		return fiber.ErrForbidden
	}

	err := r.logout(c)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.Redirect().Status(fiber.StatusSeeOther).To(r.basePath + "/" + loginPath)
}
