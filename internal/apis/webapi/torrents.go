package webapi

import (
	"mime"
	"path"
	"strings"
	"unicode"

	"github.com/anacrolix/torrent/metainfo"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/authservice"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

const torrentNotFoundMessage = "torrent not found"

func (r *Presentation) statsTorrents(c fiber.Ctx) error {
	serviceStats, _ := r.torrentorService.Stats()

	return c.JSON(fiber.Map{"serviceStats": serviceStats})
}

func (r *Presentation) download(c fiber.Ctx) error {
	type Request struct {
		Magnet string `json:"magnet" validate:"required"`
	}

	req, err := parseJSON[Request](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	torrent, err := r.torrentorService.DownloadAndSaveFromMagnet(c.Context(), req.Magnet)
	if err != nil {
		return errors.Wrap(err, "failed to start download")
	}

	return c.JSON(torrent)
}

func (r *Presentation) listTorrents(c fiber.Ctx) error {
	torrents := r.torrentorService.ListOpenTorrents()
	r.torrentorService.AddPreparedSizes(torrents...)

	return c.JSON(torrents)
}

func (r *Presentation) getTorrent(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	torrent, ok := r.torrentorService.GetTorrentByInfoHash(infoHash)
	if !ok {
		return &fiber.Error{Code: fiber.StatusNotFound, Message: torrentNotFoundMessage}
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	progress, err := r.authService.TorrentWatchProgress(c.Context(), profile.Nickname, infoHash.String())
	if err != nil {
		return authenticationFailure(c, err)
	}

	r.torrentorService.AddPreparedSizes(torrent)

	return c.JSON(struct {
		*dto.TorrentEntity
		WatchProgress map[string]authservice.WatchProgress `json:"watchProgress,omitempty"`
	}{TorrentEntity: torrent, WatchProgress: progress})
}

func (r *Presentation) getTorrentFile(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.SendFile(file.Location(), fiber.SendFile{ByteRange: true})
}

func (r *Presentation) findTorrentFile(c fiber.Ctx) (*dto.FileEntity, error) {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return r.findFile(infoHash, c.Params("pathHash"))
}

func (r *Presentation) findFile(infoHash metainfo.Hash, pathHash string) (*dto.FileEntity, error) {
	torrent, ok := r.torrentorService.GetTorrentByInfoHash(infoHash)
	if !ok {
		return nil, fiber.NewError(fiber.StatusNotFound, torrentNotFoundMessage)
	}

	file, ok := torrent.FileHashMap[pathHash]
	if !ok {
		return nil, fiber.NewError(fiber.StatusNotFound, "file not found")
	}

	return file, nil
}

func (r *Presentation) getTorrentArchive(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	name, stream, err := r.torrentorService.OpenTorrentArchive(c.Context(), infoHash)

	switch {
	case errors.Is(err, torrentorservice.ErrDownloadNotFound):
		return fiber.NewError(fiber.StatusNotFound, torrentNotFoundMessage)
	case errors.Is(err, torrentorservice.ErrArchiveIncomplete):
		return fiber.NewError(fiber.StatusConflict, torrentorservice.ErrArchiveIncomplete.Error())
	case err != nil:
		return errors.Wrap(err, "open torrent archive")
	}

	c.Set(fiber.HeaderContentType, "application/zip")

	filename := torrentArchiveFilename(name, infoHash.String())
	c.Set(fiber.HeaderContentDisposition, mime.FormatMediaType("attachment", map[string]string{"filename": filename}))

	return c.SendStream(stream)
}

func torrentArchiveFilename(name, hash string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return -1
		}

		return char
	}, name)
	name = strings.Trim(name, ". ")

	if name == "" || name == "/" {
		name = hash
	}

	return name + ".zip"
}

func (r *Presentation) deleteTorrent(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	ok, err := r.torrentorService.DeleteTorrentByInfoHash(c.Context(), infoHash)
	if errors.Is(err, torrentorservice.ErrArchiveInUse) {
		return fiber.NewError(fiber.StatusConflict, torrentorservice.ErrArchiveInUse.Error())
	}

	if err != nil {
		return errors.Wrap(err, "delete torrent")
	}

	r.rooms.endMatching(func(room *watchRoom) bool { return room.video.hash == infoHash })

	if !ok {
		return &fiber.Error{Code: fiber.StatusNotFound, Message: torrentNotFoundMessage}
	}

	return c.JSON(fiber.Map{"success": true})
}
