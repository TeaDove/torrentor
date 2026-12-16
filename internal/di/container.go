package di

import (
	"context"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/go-co-op/gocron/v2"

	"github.com/teadove/torrentor/internal/apis/webapi"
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
}

func Build(ctx context.Context, config settings.Settings) (*Container, error) {
	torrentSupplier, err := torrentsupplier.NewSupplier(torrent.NewDefaultClientConfig(), config.DataDir)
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

	scheduler.Start()

	webPresentation := webapi.NewPresentation(torrentorService)

	container := &Container{
		WebPresentation: webPresentation,
		scheduler:       scheduler,
		torrentSupplier: torrentSupplier,
		torrentService:  torrentorService,
	}

	return container, nil
}

func (r *Container) Close() error {
	schedulerErr := r.scheduler.Shutdown()

	r.torrentService.Close()

	return errors.Wrap(errors.Join(schedulerErr, r.torrentSupplier.Close()), "close torrentor")
}
