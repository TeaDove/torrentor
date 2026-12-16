package api_presentation

import (
	"context"
	"time"
	"torrentor/backend/services/torrentor_service"
	"torrentor/backend/utils/validators_utils"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/pkg/errors"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	recovery "github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/teadove/teasutils/fiberutils"
)

type Presentation struct {
	torrentorService *torrentor_service.Service
}

func NewPresentation(torrentorService *torrentor_service.Service) *Presentation {
	return &Presentation{torrentorService: torrentorService}
}

func (r *Presentation) BuildApp(ctx context.Context) *fiber.App {
	app := fiber.New(fiber.Config{
		Immutable:    true,
		ErrorHandler: fiberutils.ErrHandler(),
	})
	app.Use(recovery.New(recovery.Config{EnableStackTrace: true}))
	app.Use(fiberutils.MiddlewareLogger(ctx))
	app.Use(fiberutils.MiddlewareCtxTimeout(time.Minute))
	app.Use(cors.New(cors.ConfigDefault))

	api := app.Group("/api")
	api.Get("/torrents", r.listTorrents)
	api.Get("/stats", r.statsTorrents)

	api.Get("/torrents/:infoHash", r.getTorrent)
	api.Get("/torrents/:infoHash/files/:pathHash", r.getTorrentFile)
	api.Delete("/torrents/:infoHash", r.deleteTorrent)
	api.Post("/torrents/download", r.download)

	return app
}

func parseJSON[T any](c fiber.Ctx) (T, error) {
	var value T

	err := c.Bind().Body(&value)
	if err != nil {
		return value, sentUnprocessable(errors.Wrap(err, "failed to body parse"))
	}

	err = validators_utils.Validate.Struct(value)
	if err != nil {
		return value, sentUnprocessable(errors.Wrap(err, "failed to validate"))
	}

	return value, nil
}

func sentUnprocessable(err error) error {
	return &fiber.Error{Code: fiber.StatusUnprocessableEntity, Message: err.Error()}
}

func getInfoHashParams(c fiber.Ctx) (metainfo.Hash, error) {
	var hash metainfo.Hash

	err := hash.FromHexString(c.Params("infoHash"))
	if err != nil {
		return metainfo.Hash{}, sentUnprocessable(errors.Wrap(err, "failed to get info hash"))
	}

	return hash, nil
}
