package webapi

import (
	_ "embed"

	"github.com/gofiber/fiber/v3"
)

//go:embed web/index.html
var indexHTML string

//go:embed web/torrentor.css
var stylesheet string

//go:embed web/torrentor.js
var script string

func registerWebRoutes(app *fiber.App) {
	index := serveWebAsset("text/html; charset=utf-8", indexHTML)
	app.Get("/", index)
	app.Get("/torrents/:infoHash", index)
	app.Get("/assets/torrentor.css", serveWebAsset("text/css; charset=utf-8", stylesheet))
	app.Get("/assets/torrentor.js", serveWebAsset("text/javascript; charset=utf-8", script))
}

func serveWebAsset(contentType, body string) fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, contentType)

		return c.SendString(body)
	}
}

func sandboxFileResponse(c fiber.Ctx) error {
	c.Set(fiber.HeaderContentSecurityPolicy, "sandbox")

	return c.Next()
}
