package torrentsupplier

import (
	"context"
	"time"

	"github.com/anacrolix/torrent/metainfo"

	"github.com/anacrolix/torrent"
	"github.com/rs/zerolog"

	"github.com/cockroachdb/errors"
)

func (r *Supplier) ExportStats(ctx context.Context, t *torrent.Torrent) <-chan torrent.TorrentStats {
	torrentStats := make(chan torrent.TorrentStats)
	ticker := time.NewTicker(time.Second)

	go func() {
		defer close(torrentStats)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				select {
				case torrentStats <- t.Stats():
				case <-t.Complete().On():
					return
				case <-ctx.Done():
					return
				}

			case <-t.Complete().On():
				zerolog.Ctx(ctx).Info().Str("torrent", t.Name()).Msg("download.complete")
				return
			case <-ctx.Done():
				zerolog.Ctx(ctx).Info().Str("torrent", t.Name()).Msg("ctx.canceled.but.not.download")
				return
			}
		}
	}()

	return torrentStats
}

func waitForInfo(ctx context.Context, torrentObj *torrent.Torrent) error {
	select {
	case <-torrentObj.GotInfo():
		return nil
	case <-torrentObj.Closed():
		return errors.New("torrent closed before receiving metadata")
	case <-ctx.Done():
		return errors.Wrap(ctx.Err(), "failed to get torrent info")
	}
}

func (r *Supplier) AddMagnetAndWait(ctx context.Context, magnetLink string) (*torrent.Torrent, error) {
	spec, err := torrent.TorrentSpecFromMagnetUri(magnetLink)
	if err != nil {
		return nil, errors.Wrap(err, "parse magnet")
	}

	torrentObj, added, err := r.client.AddTorrentSpec(spec)
	if err != nil {
		return nil, errors.Wrap(err, "add magnet")
	}

	return awaitTorrent(ctx, torrentObj, added)
}

func (r *Supplier) GetTorrentByInfoHash(ctx context.Context, infoHash metainfo.Hash) (*torrent.Torrent, error) {
	torrentObj, added := r.client.AddTorrentInfoHash(infoHash)

	return awaitTorrent(ctx, torrentObj, added)
}

func awaitTorrent(ctx context.Context, torrentObj *torrent.Torrent, added bool) (*torrent.Torrent, error) {
	err := waitForInfo(ctx, torrentObj)
	if err != nil {
		if added {
			torrentObj.Drop()
		}

		return nil, errors.Wrap(err, "wait for metadata")
	}

	return torrentObj, nil
}

func (r *Supplier) AddSavedTorrent(infoHash metainfo.Hash, metadata *metainfo.MetaInfo) (*torrent.Torrent, error) {
	spec, err := torrent.TorrentSpecFromMetaInfoErr(metadata)
	if err != nil {
		return nil, errors.Wrap(err, "read torrent metadata")
	}

	expected := spec.InfoHash
	if expected.IsZero() && spec.InfoHashV2.Ok {
		expected = *spec.InfoHashV2.Value.ToShort()
	}

	if infoHash != expected {
		return nil, errors.New("metadata does not match torrent hash")
	}

	torrentObj, _, err := r.client.AddTorrentSpec(spec)
	if err != nil {
		return nil, errors.Wrap(err, "add torrent metadata")
	}

	return torrentObj, nil
}
