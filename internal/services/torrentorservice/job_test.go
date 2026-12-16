package torrentorservice

import (
	"context"
	"testing"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/stretchr/testify/require"
	"github.com/teadove/teasutils/serviceutils/loggerutils"

	"github.com/teadove/torrentor/internal/services/ffmpegservice"
	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

func getService(ctx context.Context, t *testing.T) *Service {
	t.Helper()

	torrentDataDir := t.TempDir()
	unpackDataDir := t.TempDir()
	torrentSupplier, err := torrentsupplier.NewSupplier(ctx, torrentDataDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, torrentSupplier.Close(ctx)) })

	ffmpegService, err := ffmpegservice.NewService(ctx)
	require.NoError(t, err)

	scheduler, err := gocron.NewScheduler(gocron.WithLocation(time.UTC))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, scheduler.Shutdown()) })

	torrentorService, err := NewService(
		ctx,
		torrentSupplier,
		ffmpegService,
		scheduler,
		torrentDataDir,
		unpackDataDir,
		time.Now().UTC(),
	)
	require.NoError(t, err)

	scheduler.Start()

	return torrentorService
}

func TestIntegration_TorrentorService_Job_Ok(t *testing.T) {
	t.Parallel()

	ctx := loggerutils.AddLoggerToCtx(t.Context())
	service := getService(ctx, t)

	mangetLink := "magnet:?xt=urn:btih:1AE80FD51FC9591C3369EC1BFA0EDBD3E6CDF019&tr=http%3A%2F%2Fbt.t-ru.org%2Fann%3Fmagnet&dn=%D0%AD%D1%80%D0%B8%D1%85%20%D0%9C%D0%B0%D1%80%D0%B8%D1%8F%20%D0%A0%D0%B5%D0%BC%D0%B0%D1%80%D0%BA%20-%20%D0%A1%D0%BE%D0%B1%D1%80%D0%B0%D0%BD%D0%B8%D0%B5%20%D1%81%D0%BE%D1%87%D0%B8%D0%BD%D0%B5%D0%BD%D0%B8%D0%B9%20%D0%B2%2016%20%D1%82%D0%BE%D0%BC%D0%B0%D1%85%20%5B2011%2C%20EPUB%2C%20RUS%5D" //nolint: lll // FP

	_, err := service.DownloadAndSaveFromMagnet(ctx, mangetLink)
	require.NoError(t, err)

	err = service.restartDownloadForAllTorrents(ctx)
	require.NoError(t, err)
}
