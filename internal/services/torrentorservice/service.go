package torrentorservice

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/go-co-op/gocron/v2"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/services/ffmpegservice"
	"github.com/teadove/torrentor/internal/suppliers/torrentsupplier"
)

const restartInterval = 5 * time.Minute

type Service struct {
	torrentSupplier *torrentsupplier.Supplier
	ffmpegService   *ffmpegservice.Service

	hashToTorrent        map[metainfo.Hash]*activeDownload
	hashToTorrentMu      sync.RWMutex
	controls             downloadControls
	traffic              transferSample
	torrentOpsMu         sync.Mutex
	torrentOps           map[metainfo.Hash]chan struct{}
	pendingOps           sync.WaitGroup
	monitors             sync.WaitGroup
	playbackSlot         chan struct{}
	preparedUsageMu      sync.RWMutex
	preparedUsageChanged chan struct{}
	preparedUsage        preparedUsage

	monitorContext context.Context
	stopMonitors   context.CancelFunc
	metadataDir    string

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
		torrentSupplier:      torrentSupplier,
		ffmpegService:        ffmpegService,
		torrentDataDir:       torrentDataDir,
		unpackDataDir:        unpackDataDir,
		startedAt:            startedAt,
		hashToTorrent:        make(map[metainfo.Hash]*activeDownload),
		torrentOps:           make(map[metainfo.Hash]chan struct{}),
		playbackSlot:         make(chan struct{}, playbackParallelism),
		preparedUsageChanged: make(chan struct{}, 1),
		metadataDir:          filepath.Join(torrentDataDir, ".torrentor-metadata"),
	}

	err := os.MkdirAll(r.unpackDataDir, os.ModePerm)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create unpack data directory")
	}

	err = os.MkdirAll(r.metadataDir, 0o700)
	if err != nil {
		return nil, errors.Wrap(err, "create torrent metadata directory")
	}

	err = r.loadDownloadControls()
	if err != nil {
		return nil, errors.Wrap(err, "initialize download controls")
	}

	monitorContext, stopMonitors := context.WithCancel(ctx)
	r.monitorContext = monitorContext
	r.stopMonitors = stopMonitors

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
		gocron.WithSingletonMode(gocron.LimitModeReschedule),
	)
	if err != nil {
		stopMonitors()

		return nil, errors.Wrap(err, "failed to schedule job")
	}

	counters := torrentSupplier.Stats()
	r.traffic = sampleTraffic(transferSample{}, time.Now(),
		counters.BytesReadUsefulData.Int64(), counters.BytesWrittenData.Int64())

	r.monitors.Go(func() { r.monitorProgress(monitorContext) })
	r.monitors.Go(func() { r.monitorPreparedUsage(monitorContext) })

	return r, nil
}

func (r *Service) Close() {
	r.torrentOpsMu.Lock()
	r.stopMonitors()
	r.torrentOpsMu.Unlock()

	r.pendingOps.Wait()
	r.monitors.Wait()
}
