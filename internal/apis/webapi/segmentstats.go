package webapi

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
)

type segmentStats struct {
	files    *segmentFiles
	active   atomic.Int64
	opened   atomic.Int64
	requests atomic.Int64
	bytes    atomic.Int64
	failures atomic.Int64
}

func (s *segmentStats) start(ctx context.Context) {
	if ctx.Done() == nil {
		return
	}

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.report(ctx)
			}
		}
	}()
}

func (s *segmentStats) report(ctx context.Context) {
	opened := s.opened.Swap(0)
	requests := s.requests.Swap(0)
	sent := s.bytes.Swap(0)
	failures := s.failures.Swap(0)

	if opened == 0 && requests == 0 && sent == 0 && failures == 0 {
		return
	}

	zerolog.Ctx(ctx).Info().
		Int64("active", s.active.Load()).
		Int64("opened", opened).
		Int64("requests", requests).
		Int64("bytes", sent).
		Int64("failures", failures).
		Msg("playback.segments.5s")
}
