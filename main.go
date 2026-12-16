package main

import (
	"context"
	"torrentor/backend/containers/app_container"
	"torrentor/backend/settings"

	"github.com/pkg/errors"

	"github.com/teadove/teasutils/serviceutils/loggerutils"
)

func main() {
	ctx := loggerutils.AddLoggerToCtx(context.Background())

	container, err := app_container.Build(ctx)
	if err != nil {
		panic(errors.Wrap(err, "failed to build app container"))
	}

	app := container.WebPresentation.BuildApp(ctx)

	err = app.Listen(settings.Settings.URL)
	if err != nil {
		panic(errors.Wrap(err, "failed to run app container"))
	}
}
