package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"
	"github.com/teadove/teasutils/serviceutils/loggerutils"
	_ "modernc.org/sqlite"

	"github.com/teadove/torrentor/internal/di"
	"github.com/teadove/torrentor/internal/settings"
)

func main() {
	err := run()
	if err != nil {
		panic(err)
	}
}

func run() error {
	config, err := settings.Load()
	if err != nil {
		return errors.Wrap(err, "load settings")
	}

	ctx, stop := signal.NotifyContext(loggerutils.AddLoggerToCtx(context.Background()), os.Interrupt, syscall.SIGTERM)
	defer stop()

	container, err := di.Build(ctx, config)
	if err != nil {
		return errors.Wrap(err, "build app container")
	}

	app := container.WebPresentation.BuildApp(ctx)

	err = app.Listen(config.URL, fiber.ListenConfig{GracefulContext: ctx})

	stop()

	return errors.Wrap(errors.Join(err, container.Close()), "run torrentor")
}
