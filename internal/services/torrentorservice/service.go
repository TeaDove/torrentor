package torrentorservice

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/go-co-op/gocron/v2"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

const restartInterval = 5 * time.Minute

type Service struct {
	torrentSupplier *torrentsupplier.Supplier
	ffmpegService   *ffmpegservice.Service

	hashToTorrent   map[metainfo.Hash]*dto.TorrentEntity
	hashToTorrentMu sync.RWMutex

	startedAt time.Time

	torrentDataDir string
	unpackDataDir  string
}

func NewService(
	ctx context.Context,
	torrentSupplier *torrentsupplier.Supplier,
	ffmpegService *ffmpegservice.Service,
	scheduler gocron.Scheduler,
	torrentDataDir string,
	unpackDataDir string,
	startedAt time.Time,
) (*Service, error) {
	r := &Service{
		torrentSupplier: torrentSupplier,
		ffmpegService:   ffmpegService,
		torrentDataDir:  torrentDataDir,
		unpackDataDir:   unpackDataDir,
		startedAt:       startedAt,
		hashToTorrent:   make(map[metainfo.Hash]*dto.TorrentEntity, 10),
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
