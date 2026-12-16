package torrentorservice

import (
	"context"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
)

func (r *Service) beginTorrentOperation(ctx context.Context, hash metainfo.Hash) (func(), error) {
	for {
		err := ctx.Err()
		if err != nil {
			return nil, errors.Wrap(err, "start torrent operation")
		}

		done, release := r.reserveTorrentOperation(hash)
		if release != nil {
			return release, nil
		}

		select {
		case <-ctx.Done():
			return nil, errors.Wrap(ctx.Err(), "wait for torrent operation")
		case <-r.monitorContext.Done():
			return nil, errors.Wrap(r.monitorContext.Err(), "torrent service stopped")
		case <-done:
		}
	}
}

func (r *Service) reserveTorrentOperation(hash metainfo.Hash) (<-chan struct{}, func()) {
	r.torrentOpsMu.Lock()
	defer r.torrentOpsMu.Unlock()

	if r.monitorContext.Err() != nil {
		return nil, nil
	}

	done, exists := r.torrentOps[hash]
	if exists {
		return done, nil
	}

	done = make(chan struct{})
	r.torrentOps[hash] = done
	r.pendingOps.Add(1)

	return nil, func() {
		r.torrentOpsMu.Lock()
		delete(r.torrentOps, hash)
		close(done)
		r.torrentOpsMu.Unlock()

		r.pendingOps.Done()
	}
}

func (r *Service) newMetadataContext(ctx context.Context) (context.Context, context.CancelFunc) {
	metadataCtx, cancel := context.WithTimeout(ctx, metadataTimeout)
	stop := context.AfterFunc(r.monitorContext, cancel)

	return metadataCtx, func() {
		stop()
		cancel()
	}
}
