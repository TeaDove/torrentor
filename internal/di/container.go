package di

import (
	"context"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/go-co-op/gocron/v2"

	"github.com/teadove/torrentor/internal/apis/webapi"
	"github.com/teadove/torrentor/internal/services/authservice"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
	"github.com/teadove/torrentor/internal/settings"
	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

type Container struct {
	WebPresentation *webapi.Presentation

	scheduler       gocron.Scheduler
	torrentSupplier *torrentsupplier.Supplier
	torrentService  *torrentorservice.Service
	authService     *authservice.Service
}

func Build(ctx context.Context, config settings.Settings) (*Container, error) {
	torrentConfig := torrent.NewDefaultClientConfig()
	torrentConfig.Seed = true

	torrentSupplier, err := torrentsupplier.NewSupplier(torrentConfig, config.DataDir)
	if err != nil {
		return nil, errors.Wrap(err, "could not create torrent supplier")
	}

	ffmpegService, err := ffmpegservice.NewService(ctx)
	if err != nil {
		return nil, errors.Wrap(errors.Join(err, torrentSupplier.Close()), "create ffmpeg service")
	}

	scheduler, err := gocron.NewScheduler(gocron.WithLocation(time.UTC))
	if err != nil {
		return nil, errors.Wrap(errors.Join(err, torrentSupplier.Close()), "create scheduler")
	}

	torrentorService, err := torrentorservice.NewService(
		ctx,
		torrentSupplier,
		ffmpegService,
		scheduler,
		config.DataDir,
		config.UnpackDataDir,
		config.StartedAt,
	)
	if err != nil {
		return nil, errors.Wrap(errors.Join(err, scheduler.Shutdown(), torrentSupplier.Close()), "create torrent service")
	}

	authService, err := authservice.New(ctx, config.DataDir, config.AdminPassword)
	if err != nil {
		schedulerErr := scheduler.Shutdown()

		torrentorService.Close()

		return nil, errors.Wrap(errors.Join(err, schedulerErr, torrentSupplier.Close()), "create authentication service")
	}

	scheduler.Start()

	webPresentation := webapi.NewPresentation(torrentorService, authService, config.SecureCookies, config.BasePath)
	webPresentation.LimitHLS(ctx, config.UnpackDataDir, config.HLSMbps)

	container := &Container{
		WebPresentation: webPresentation,
		scheduler:       scheduler,
		torrentSupplier: torrentSupplier,
		torrentService:  torrentorService,
		authService:     authService,
	}

	return container, nil
}

func (r *Container) Close() error {
	schedulerErr := r.scheduler.Shutdown()

	r.torrentService.Close()

	return errors.Wrap(errors.Join(schedulerErr, r.torrentSupplier.Close(), r.authService.Close()), "close torrentor")
}
