package main

import (
	"context"

	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/serviceutils/loggerutils"

	"github.com/teadove/torrentor/internal/di"
	"github.com/teadove/torrentor/internal/settings"
)

func main() {
	config, err := settings.Load()
	if err != nil {
		panic(err)
	}

	ctx := loggerutils.AddLoggerToCtx(context.Background())

	container, err := di.Build(ctx, config)
	if err != nil {
		panic(errors.Wrap(err, "failed to build app container"))
	}

	app := container.WebPresentation.BuildApp(ctx)

	err = app.Listen(config.URL)
	if err != nil {
		panic(errors.Wrap(err, "failed to run app container"))
	}
}
