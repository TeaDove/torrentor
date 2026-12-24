package webapi

import (
	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

type pauseRequest struct {
	Paused *bool `json:"paused" validate:"required"`
}

type priorityRequest struct {
	Priority *bool `json:"priority" validate:"required"`
}

func (r *Presentation) setAllPaused(c fiber.Ctx) error {
	request, err := parseJSON[pauseRequest](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.torrentorService.SetAllPaused(c.Context(), *request.Paused)
	if err != nil {
		return errors.Wrap(err, "set download pause")
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) setTorrentPaused(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	request, err := parseJSON[pauseRequest](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.torrentorService.SetTorrentPaused(c.Context(), infoHash, *request.Paused)
	if err != nil {
		return downloadControlError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) setAllSeedingPaused(c fiber.Ctx) error {
	request, err := parseJSON[pauseRequest](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.torrentorService.SetAllSeedingPaused(c.Context(), *request.Paused)
	if err != nil {
		return errors.Wrap(err, "set seeding pause")
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) setTorrentSeedingPaused(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	request, err := parseJSON[pauseRequest](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.torrentorService.SetTorrentSeedingPaused(c.Context(), infoHash, *request.Paused)
	if err != nil {
		return downloadControlError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) setFilePriority(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	request, err := parseJSON[priorityRequest](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.torrentorService.SetFilePriority(c.Context(), infoHash, c.Params("pathHash"), *request.Priority)
	if err != nil {
		return downloadControlError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func downloadControlError(err error) error {
	switch {
	case errors.Is(err, torrentorservice.ErrDownloadNotFound):
		return fiber.NewError(fiber.StatusNotFound, torrentNotFoundMessage)
	case errors.Is(err, torrentorservice.ErrFileNotFound):
		return fiber.NewError(fiber.StatusNotFound, "file not found")
	default:
		return errors.Wrap(err, "update download control")
	}
}

func (r *Presentation) setTorrentPrepare(c fiber.Ctx) error {
	infoHash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	request, err := parseJSON[dto.PrepareOptions](c, r.validator)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.torrentorService.SetTorrentPrepare(c.Context(), infoHash, request)
	if err != nil {
		return downloadControlError(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}
