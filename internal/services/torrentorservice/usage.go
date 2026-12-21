package torrentorservice

import (
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"

	"github.com/teadove/torrentor/internal/dto"
)

const preparedUsageInterval = time.Minute

type preparedUsage struct {
	measuredAt time.Time
	bytes      convutils.Byte
	freeSize   *convutils.Byte
	torrents   map[string]convutils.Byte
	files      map[string]convutils.Byte
}

func (r *Service) storageUsage() preparedUsage {
	r.preparedUsageMu.Lock()
	defer r.preparedUsageMu.Unlock()

	if r.unpackDataDir == "" || time.Since(r.preparedUsage.measuredAt) < preparedUsageInterval {
		return r.preparedUsage
	}

	usage, err := preparedDirectoryUsage(r.unpackDataDir)
	if err != nil {
		zerolog.Ctx(r.monitorContext).Warn().Err(err).Msg("playback.storage.failed")
		usage = r.preparedUsage
	}

	usage.measuredAt = time.Now()

	freeSize, err := availableStorage(r.torrentDataDir)
	if err != nil {
		zerolog.Ctx(r.monitorContext).Warn().Err(err).Msg("storage.free.failed")
	} else {
		usage.freeSize = new(freeSize)
	}

	r.preparedUsage = usage

	return usage
}

func (r *Service) AddPreparedSizes(torrents ...*dto.TorrentEntity) {
	usage := r.storageUsage()

	for _, torrent := range torrents {
		hash := torrent.InfoHash.String()
		torrent.PreparedSize = usage.torrents[hash]

		for _, file := range torrent.FileHashMap {
			file.PreparedSize = usage.files[hash+"/"+file.PathHash]
		}
	}
}

func preparedDirectoryUsage(directory string) (preparedUsage, error) {
	usage := preparedUsage{torrents: make(map[string]convutils.Byte), files: make(map[string]convutils.Byte)}

	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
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

		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return errors.Wrap(err, "resolve prepared file")
		}

		usage.add(filepath.ToSlash(relative), convutils.Byte(info.Size()))

		return nil
	})

	return usage, errors.Wrap(err, "measure prepared media")
}

func (r *preparedUsage) add(path string, size convutils.Byte) {
	r.bytes += size

	hash, remainder, ok := strings.Cut(path, "/")
	if !ok {
		return
	}

	r.torrents[hash] += size

	file, _, ok := strings.Cut(remainder, "/")
	if ok {
		r.files[hash+"/"+file] += size
	}
}

func (r *Service) invalidatePreparedSize() {
	r.preparedUsageMu.Lock()
	r.preparedUsage.measuredAt = time.Time{}
	r.preparedUsageMu.Unlock()
}
