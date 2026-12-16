package torrentor_service

import (
	"context"
	"os"
	"sync"
	"time"
	"torrentor/backend/schemas"
	"torrentor/backend/services/ffmpeg_service"
	"torrentor/backend/suppliers/torrent_supplier"

	"github.com/anacrolix/torrent/metainfo"

	"github.com/go-co-op/gocron/v2"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
)

const restartInterval = 5 * time.Minute

type Service struct {
	torrentSupplier *torrent_supplier.Supplier
	ffmpegService   *ffmpeg_service.Service

	hashToTorrent   map[metainfo.Hash]*schemas.TorrentEntity
	hashToTorrentMu sync.RWMutex

	torrentDataDir string
	unpackDataDir  string
}

func NewService(
	ctx context.Context,
	torrentSupplier *torrent_supplier.Supplier,
	ffmpegService *ffmpeg_service.Service,
	scheduler gocron.Scheduler,
	torrentDataDir string,
	unpackDataDir string,
) (*Service, error) {
	r := &Service{
		torrentSupplier: torrentSupplier,
		ffmpegService:   ffmpegService,
		torrentDataDir:  torrentDataDir,
		unpackDataDir:   unpackDataDir,
		hashToTorrent:   make(map[metainfo.Hash]*schemas.TorrentEntity, 10),
	}

	err := os.MkdirAll(r.unpackDataDir, os.ModePerm)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create unpack data directory")
	}

	_, err = os.ReadDir(r.torrentDataDir)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read torrent data dir")
	}

	_, err = scheduler.NewJob(
		gocron.DurationJob(restartInterval),
		gocron.NewTask(func(jobContext context.Context) {
			runErr := r.restartDownloadForAllTorrents(jobContext)
			if runErr != nil {
				zerolog.Ctx(jobContext).Error().Err(runErr).Msg("failed to restart download")
			}
		}),
		gocron.WithContext(ctx),
		gocron.WithStartAt(gocron.WithStartImmediately()),
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to schedule job")
	}

	return r, nil
}
