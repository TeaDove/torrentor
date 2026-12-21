//go:build !linux

package torrentorservice

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/utils/convutils"
)

func availableStorage(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	content, err := exec.CommandContext(ctx, "df", "-Pk", path).Output()
	if err != nil {
		return "", errors.Wrap(err, "read download filesystem space")
	}

	_, row, ok := strings.Cut(string(content), "\n")
	fields := strings.Fields(row)

	if !ok || len(fields) < 6 {
		return "", errors.New("invalid download filesystem report")
	}

	available, err := strconv.ParseUint(fields[3], 10, 64)
	if err != nil {
		return "", errors.Wrap(err, "parse available filesystem blocks")
	}

	return (convutils.Byte(available) * 1024).String(), nil
}
