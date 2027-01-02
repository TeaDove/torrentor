package webapi

import (
	_ "embed"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
)

//go:embed web/index.html
var indexHTML string

//go:embed web/header.html
var headerHTML string

//go:embed web/login.html
var loginHTML string

//go:embed web/watch.html
var watchHTML string

//go:embed web/tv.js
var tvScript string

//go:embed web/watch.js
var watchScript string

//go:embed web/player.js
var playerScript string

//go:embed web/segments.js
var segmentScript string

//go:embed web/speeds.js
var speedScript string

//go:embed web/roomjoin.html
var roomJoinHTML string

//go:embed web/roomjoin.js
var roomJoinScript string

//go:embed web/watchroom.js
var watchRoomScript string

//go:embed web/watchhistory.js
var watchHistoryScript string

//go:embed web/favicon.png
var favicon string

//go:embed web/vendor/hls.min.js
var hlsScript string

//go:embed web/vendor/hls.LICENSE
var hlsLicense string

//go:embed web/vendor/hls.APACHE-2.0
var apacheLicense string

//go:embed web/torrentor.css
var stylesheet string

//go:embed web/auth.css
var authStyles string

//go:embed web/torrentor.js
var script string

//go:embed web/feedback.css
var feedbackStyles string

//go:embed web/feedback.js
var feedbackScript string

//go:embed web/request.js
var requestScript string

//go:embed web/login.js
var loginScript string

//go:embed web/account.js
var accountScript string

//go:embed web/prepare.js
var prepareScript string

//go:embed web/paths.js
var pathsScript string

func (r *Presentation) registerWebRoutes(site fiber.Router) {
	index := r.serveIndex()
	site.Get("/", r.requirePage, index)
	site.Get("/history", r.requirePage, index)
	site.Get("/torrents/:infoHash", r.requirePage, index)
	site.Get("/torrents/:infoHash/watch/:pathHash", r.requirePage, r.watchVideo)
	site.Get("/login", r.loginPage)
	site.Post("/logout", r.requireMutationOrigin, r.logoutForm)

	site.Get("/assets/torrentor.css", serveWebAsset("text/css; charset=utf-8", stylesheet))
	site.Get("/assets/auth.css", serveWebAsset("text/css; charset=utf-8", authStyles))
	site.Get("/assets/torrentor.js", serveWebScript(script))
	site.Get("/assets/feedback.css", serveWebAsset("text/css; charset=utf-8", feedbackStyles))
	site.Get("/assets/feedback.js", serveWebScript(feedbackScript))
	site.Get("/assets/request.js", serveWebScript(requestScript))
	site.Get("/assets/login.js", serveWebScript(loginScript))
	site.Get("/assets/account.js", serveWebScript(accountScript))
	site.Get("/assets/paths.js", serveWebScript(pathsScript))
	site.Get("/assets/prepare.js", serveWebScript(prepareScript))
	site.Get("/assets/tv.js", serveWebScript(tvScript))
	site.Get("/assets/watch.js", serveWebScript(watchScript))
	site.Get("/assets/player.js", serveWebScript(playerScript))
	site.Get("/assets/segments.js", serveWebScript(segmentScript))
	site.Get("/assets/speeds.js", serveWebScript(speedScript))
	site.Get("/assets/roomjoin.js", serveWebScript(roomJoinScript))
	site.Get("/assets/watchroom.js", serveWebScript(watchRoomScript))
	site.Get("/assets/watchhistory.js", serveWebScript(watchHistoryScript))
	site.Get("/assets/favicon.png", serveWebAsset("image/png", favicon))
	site.Get("/assets/hls.min.js", serveWebScript(hlsScript))
	site.Get("/assets/hls.LICENSE", serveWebAsset("text/plain; charset=utf-8", hlsLicense+"\n"+apacheLicense))
}

func (r *Presentation) serveIndex() fiber.Handler {
	document := r.renderHTML(indexHTML)

	return func(c fiber.Ctx) error {
		if tvClass(c) != "" {
			return r.tvLibrary(c)
		}

		return sendHTML(c, document)
	}
}

func (r *Presentation) watchVideo(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	err = validateWatchFile(file)
	if err != nil {
		return errors.WithStack(err)
	}

	if tvClass(c) != "" {
		return r.tvWatch(c, file)
	}

	return r.sendWatchVideo(c, file, nil)
}

func validateWatchFile(file *dto.FileEntity) error {
	if !file.IsVideo() {
		return fiber.NewError(fiber.StatusNotFound, "video not found")
	}

	if !file.Completed {
		return fiber.NewError(fiber.StatusConflict, "video download is not complete")
	}

	return nil
}

func adjacentVideos(current *dto.FileEntity) (*dto.FileEntity, *dto.FileEntity) {
	var previous *dto.FileEntity

	for _, file := range current.Torrent.FlatFiles() {
		if !file.IsVideo() {
			continue
		}

		if file.Path > current.Path {
			return previous, file
		}

		if file.Path < current.Path {
			previous = file
		}
	}

	return previous, nil
}

func navigationAttributes(file *dto.FileEntity) string {
	if file == nil {
		return "disabled"
	}

	if !file.Completed {
		return `disabled title="Waiting for download · ` + html.EscapeString(file.Name) + `"`
	}

	return `data-file="` + html.EscapeString(file.PathHash) + `" title="` + html.EscapeString(file.Name) + `"`
}

func (r *Presentation) sendWatchVideo(c fiber.Ctx, file *dto.FileEntity, room *watchRoom) error {
	detail := "torrents/" + file.Torrent.InfoHash.String()
	media := "api/" + detail + "/files/" + file.PathHash
	progress, hash, pathHash := media+"/watch-progress", file.Torrent.InfoHash.String(), file.PathHash

	previous, next := adjacentVideos(file)
	navigation := ""

	if previous == nil && next == nil {
		navigation = "hidden"
	}

	document := r.renderHTML(
		watchHTML,
		"{{navigation}}", navigation,
		"{{previous_video}}", navigationAttributes(previous),
		"{{next_video}}", navigationAttributes(next),
		"{{video_title}}", html.EscapeString(file.Name),
		"{{download_source}}", html.EscapeString(media),
		"{{video_attributes}}", watchVideoAttributes(file, media, room),
		"{{watch_source}}", html.EscapeString(progress),
		"{{watch_clock}}", strconv.FormatInt(time.Now().UnixMilli(), 10),
		"{{torrent_page}}", html.EscapeString(detail),
		"{{torrent_hash}}", html.EscapeString(hash),
		"{{file_hash}}", html.EscapeString(pathHash),
	)

	return sendHTML(c, document)
}

func (r *Presentation) renderHTML(document string, values ...string) string {
	values = append(values, "{{base_href}}", html.EscapeString(r.basePath+"/"), "{{site_header}}", headerHTML)

	return strings.NewReplacer(values...).Replace(document)
}

func watchVideoAttributes(file *dto.FileEntity, media string, room *watchRoom) string {
	source := media + "/playback"

	attributes := "data-playback=\"" + html.EscapeString(source) + "\""
	if file.PlaybackFormat() == "" {
		attributes += " data-media=\"" + html.EscapeString(media) + "\""
	}

	if room == nil {
		return attributes + " autoplay"
	}

	attributes += " data-room=\"" + html.EscapeString(room.path()) + "\""
	attributes += " data-invitation=\"" + html.EscapeString(room.invitation) + "\""

	return attributes
}

func sendHTML(c fiber.Ctx, document string) error {
	c.Set(fiber.HeaderCacheControl, noStore)
	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")

	return c.SendString(strings.Replace(document, "{{theme_attribute}}", pageThemeAttribute(c), 1))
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
