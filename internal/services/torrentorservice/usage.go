package torrentorservice

import (
	"io/fs"
	"path/filepath"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"
)

const preparedUsageInterval = time.Minute

type preparedUsage struct {
	measuredAt time.Time
	bytes      convutils.Byte
}

func (r *Service) preparedSize() convutils.Byte {
	r.preparedUsageMu.Lock()
	defer r.preparedUsageMu.Unlock()

	if r.unpackDataDir == "" || time.Since(r.preparedUsage.measuredAt) < preparedUsageInterval {
		return r.preparedUsage.bytes
	}

	size, err := preparedDirectorySize(r.unpackDataDir)
	r.preparedUsage.measuredAt = time.Now()

	if err != nil {
		zerolog.Ctx(r.monitorContext).Warn().Err(err).Msg("playback.storage.failed")
	} else {
		r.preparedUsage.bytes = size
	}

	return r.preparedUsage.bytes
}

func preparedDirectorySize(directory string) (convutils.Byte, error) {
	var size convutils.Byte

	err := filepath.WalkDir(directory, func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}

			return errors.Wrap(walkErr, "read prepared directory")
		}

		if !entry.Type().IsRegular() {
			return nil
		}

		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		if err != nil {
			return errors.Wrap(err, "read prepared file size")
		}

		size += convutils.Byte(info.Size())

		return nil
	})

	return size, errors.Wrap(err, "measure prepared media")
}

func (r *Service) invalidatePreparedSize() {
	r.preparedUsageMu.Lock()
	r.preparedUsage.measuredAt = time.Time{}
	r.preparedUsageMu.Unlock()
}
