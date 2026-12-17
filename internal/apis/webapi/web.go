package webapi

import (
	_ "embed"
	"html"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"
)

//go:embed web/index.html
var indexHTML string

//go:embed web/login.html
var loginHTML string

//go:embed web/watch.html
var watchHTML string

//go:embed web/torrentor.css
var stylesheet string

//go:embed web/auth.css
var authStyles string

//go:embed web/torrentor.js
var script string

//go:embed web/login.js
var loginScript string

//go:embed web/account.js
var accountScript string

//go:embed web/paths.js
var pathsScript string

func (r *Presentation) registerWebRoutes(site fiber.Router) {
	index := r.serveHTML(indexHTML)
	site.Get("/", r.requirePage, index)
	site.Get("/torrents/:infoHash", r.requirePage, index)
	site.Get("/torrents/:infoHash/watch/:pathHash", r.requirePage, r.watchVideo)
	site.Get("/login", r.serveHTML(loginHTML))

	site.Get("/assets/torrentor.css", serveWebAsset("text/css; charset=utf-8", stylesheet))
	site.Get("/assets/auth.css", serveWebAsset("text/css; charset=utf-8", authStyles))
	site.Get("/assets/torrentor.js", serveWebScript(script))
	site.Get("/assets/login.js", serveWebScript(loginScript))
	site.Get("/assets/account.js", serveWebScript(accountScript))
	site.Get("/assets/paths.js", serveWebScript(pathsScript))
}

func (r *Presentation) serveHTML(document string) fiber.Handler {
	document = strings.ReplaceAll(document, "{{base_href}}", html.EscapeString(r.basePath+"/"))

	return func(c fiber.Ctx) error {
		return sendHTML(c, document)
	}
}

func (r *Presentation) watchVideo(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	if !file.IsVideo() {
		return fiber.NewError(fiber.StatusNotFound, "video not found")
	}

	if !file.Completed {
		return fiber.NewError(fiber.StatusConflict, "video download is not complete")
	}

	detail := "torrents/" + file.Torrent.InfoHash.String()
	document := strings.NewReplacer(
		"{{base_href}}", html.EscapeString(r.basePath+"/"),
		"{{video_title}}", html.EscapeString(file.Name),
		"{{video_source}}", html.EscapeString("api/"+detail+"/files/"+file.PathHash),
		"{{torrent_page}}", html.EscapeString(detail),
	).Replace(watchHTML)

	return sendHTML(c, document)
}

func sendHTML(c fiber.Ctx, document string) error {
	c.Set(fiber.HeaderCacheControl, noStore)
	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")

	return c.SendString(document)
}

func serveWebScript(body string) fiber.Handler {
	return serveWebAsset("text/javascript; charset=utf-8", body)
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
