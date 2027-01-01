package webapi

import (
	"context"
	"html/template"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v3"
	recovery "github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/teadove/teasutils/fiberutils"

	"github.com/teadove/torrentor/internal/services/authservice"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

type Presentation struct {
	torrentorService *torrentorservice.Service
	authService      *authservice.Service
	secureCookies    bool
	basePath         string
	validator        *validator.Validate
	rooms            roomStore
	segmentStats     segmentStats
	tvTemplate       *template.Template
	tvSegments       *tvCache
}

func NewPresentation(
	torrentorService *torrentorservice.Service,
	authService *authservice.Service,
	secureCookies bool,
	basePath string,
) *Presentation {
	return &Presentation{
		torrentorService: torrentorService,
		authService:      authService,
		secureCookies:    secureCookies,
		basePath:         basePath,
		validator:        validator.New(validator.WithRequiredStructEnabled()),
		rooms:            roomStore{rooms: make(map[string]*watchRoom)},
		tvSegments:       newTVCache(),
		tvTemplate:       template.Must(template.New("tv").Parse(tvHTML)),
	}
}

func (r *Presentation) BuildApp(ctx context.Context) *fiber.App {
	app := fiber.New(fiber.Config{
		Immutable:    true,
		ErrorHandler: fiberutils.ErrHandler(),
	})
	app.Use(recovery.New(recovery.Config{EnableStackTrace: true}))
	app.Use(fiberutils.MiddlewareLogger(ctx))
	app.Use(fiberutils.MiddlewareCtxTimeout(time.Minute))
	app.Get("/healthz", func(c fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) })

	site := app.Group(r.basePath)
	r.registerWebRoutes(site)
	r.registerRoomRoutes(ctx, site)
	r.segmentStats.start(ctx)

	api := site.Group("/api", r.requireMutationOrigin)
	api.Post("/login", r.login)
	api.Post("/logout", r.logout)
	api.Use(r.requireSession)
	api.Get("/session", r.sessionProfile)
	api.Put("/settings", r.updatePreferences)
	api.Put("/settings/subtitles", r.updateSubtitleSize)

	api.Get("/torrents", r.listTorrents)
	api.Get("/stats", r.statsTorrents)
	api.Put("/downloads/pause", r.setAllPaused)
	api.Put("/uploads/pause", r.setAllSeedingPaused)
	api.Get("/watch-history", r.watchHistory)

	api.Get("/torrents/:infoHash", r.getTorrent)
	api.Get("/torrents/:infoHash/archive", r.getTorrentArchive)
	api.Put("/torrents/:infoHash/prepare", r.setTorrentPrepare)
	api.Put("/torrents/:infoHash/pause", r.setTorrentPaused)
	api.Put("/torrents/:infoHash/upload/pause", r.setTorrentSeedingPaused)
	api.Put("/torrents/:infoHash/files/:pathHash/priority", r.setFilePriority)
	api.Get("/torrents/:infoHash/files/:pathHash", sandboxFileResponse, r.getTorrentFile)
	api.Get("/torrents/:infoHash/files/:pathHash/watch-progress", r.watchProgress)
	api.Put("/torrents/:infoHash/files/:pathHash/watch-progress", r.saveWatchProgress)
	api.Get("/torrents/:infoHash/files/:pathHash/playback", r.playbackStatus)
	api.Get("/torrents/:infoHash/files/:pathHash/playback/segments", r.segmentSocket(ctx))
	api.Put("/torrents/:infoHash/files/:pathHash/playback/choice", r.savePlaybackChoice)
	api.Put("/torrents/:infoHash/files/:pathHash/playback/subtitle-delay", r.saveSubtitleDelay)
	api.Get("/torrents/:infoHash/files/:pathHash/playback/tv/:quality/:sound/:track/:asset",
		sandboxFileResponse, r.tvAsset)
	api.Get("/torrents/:infoHash/files/:pathHash/playback/media/:asset", sandboxFileResponse, r.playbackAsset)
	api.Get("/torrents/:infoHash/files/:pathHash/playback/media/:profile/:asset", sandboxFileResponse, r.playbackAsset)
	api.Get("/torrents/:infoHash/files/:pathHash/playback/subtitles/:subtitleHash",
		sandboxFileResponse, r.playbackSubtitle)
	api.Delete("/torrents/:infoHash", r.deleteTorrent)
	api.Post("/torrents/download", r.download)

	return app
}

func parseJSON[T any](c fiber.Ctx, validator *validator.Validate) (T, error) {
	var value T

	err := c.Bind().Body(&value)
	if err != nil {
		return value, sentUnprocessable(errors.Wrap(err, "failed to body parse"))
	}

	err = validator.Struct(value)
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
