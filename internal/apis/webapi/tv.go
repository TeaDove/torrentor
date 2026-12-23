package webapi

import (
	"bytes"
	_ "embed"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/authservice"
)

//go:embed web/tv.html
var tvHTML string

type tvView struct {
	Base     string
	Nickname string
	Torrents []*dto.TorrentEntity
	Torrent  *dto.TorrentEntity
	File     *dto.FileEntity
}

func tvClass(c fiber.Ctx) string {
	if strings.Contains(c.Get(fiber.HeaderUserAgent), "NetCast") {
		return "tv"
	}

	return ""
}

func (r *Presentation) tvLibrary(c fiber.Ctx) error {
	if c.Params("infoHash") == "" {
		return r.showTV(c, tvView{Torrents: r.torrentorService.ListOpenTorrents()})
	}

	hash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	torrent, ok := r.torrentorService.GetTorrentByInfoHash(hash)
	if !ok {
		return fiber.NewError(fiber.StatusNotFound, torrentNotFoundMessage)
	}

	return r.showTV(c, tvView{Torrent: torrent})
}

func (r *Presentation) showTV(c fiber.Ctx, view tvView) error {
	view.Base = r.basePath + "/"
	view.Nickname = fiber.Locals[authservice.Profile](c, sessionProfileKey{}).Nickname

	var page bytes.Buffer

	err := r.tvTemplate.Execute(&page, view)
	if err != nil {
		return errors.Wrap(err, "render TV page")
	}

	c.Set(fiber.HeaderCacheControl, noStore)
	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")

	return c.Send(page.Bytes())
}
