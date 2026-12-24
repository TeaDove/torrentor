package torrentorservice

import (
	"syscall"

	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/utils/convutils"
)

func availableStorage(path string) (convutils.Byte, error) {
	var stats syscall.Statfs_t

	err := syscall.Statfs(path, &stats)
	if err != nil {
		return 0, errors.Wrap(err, "read download filesystem space")
	}

	blockSize := stats.Frsize
	if blockSize <= 0 {
		blockSize = stats.Bsize
	}

	size := convutils.Byte(stats.Bavail) * convutils.Byte(blockSize)

	return size, nil
}
