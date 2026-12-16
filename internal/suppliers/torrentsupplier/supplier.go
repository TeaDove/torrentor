package torrentsupplier

import (
	"context"
	"time"

	"github.com/anacrolix/torrent/storage"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
)

type Supplier struct {
	client  *torrent.Client
	storage storage.ClientImplCloser
}

func NewSupplier(config *torrent.ClientConfig, dataDir string) (*Supplier, error) {
	fileStorage := storage.NewFileByInfoHash(dataDir)
	config.DefaultStorage = fileStorage

	client, err := torrent.NewClient(config)
	if err != nil {
		return nil, errors.Wrap(errors.Join(err, fileStorage.Close()), "create torrent client")
	}

	return &Supplier{client: client, storage: fileStorage}, nil
}

func (r *Supplier) Close() error {
	errs := r.client.Close()
	return errors.Wrap(errors.Join(append(errs, r.storage.Close())...), "close torrent client")
}

func (r *Supplier) StatsChan(ctx context.Context, d time.Duration) <-chan torrent.ClientStats {
	ctx, cancel := context.WithTimeout(ctx, d)
	ticker := time.NewTicker(time.Second)
	statsChan := make(chan torrent.ClientStats)

	go func() {
		defer close(statsChan)
		defer cancel()
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				select {
				case statsChan <- r.client.Stats():
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return statsChan
}

func (r *Supplier) Stats() torrent.ClientStats {
	return r.client.Stats()
}
