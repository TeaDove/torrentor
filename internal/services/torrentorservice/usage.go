package torrentorservice

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"

	"github.com/teadove/torrentor/internal/dto"
)

const (
	preparedUsageInterval     = time.Minute
	preparedUsageRefreshDelay = 15 * time.Second
)

type preparedUsage struct {
	measuredAt time.Time
	bytes      convutils.Byte
	freeSize   *convutils.Byte
	torrents   map[string]convutils.Byte
	files      map[string]convutils.Byte
	tracks     map[string]map[string]int64
}

func (r *Service) storageUsage() preparedUsage {
	r.preparedUsageMu.RLock()
	defer r.preparedUsageMu.RUnlock()

	return r.preparedUsage
}

func (r *Service) monitorPreparedUsage(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()

	var changes <-chan struct{}

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			r.refreshPreparedUsage(ctx)
			changes = r.preparedUsageChanged

			timer.Reset(preparedUsageInterval)
		case <-changes:
			changes = nil

			timer.Reset(preparedUsageRefreshDelay)
		}
	}
}

func (r *Service) refreshPreparedUsage(ctx context.Context) {
	usage, err := preparedDirectoryUsage(ctx, r.unpackDataDir)

	if ctx.Err() != nil {
		return
	}

	previous := r.storageUsage()

	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("playback.storage.failed")

		usage = previous
	} else {
		usage.measuredAt = time.Now()
	}

	freeSize, err := availableStorage(r.torrentDataDir)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("storage.free.failed")

		usage.freeSize = previous.freeSize
	} else {
		usage.freeSize = new(freeSize)
	}

	r.preparedUsageMu.Lock()
	r.preparedUsage = usage
	r.preparedUsageMu.Unlock()
}

func (r *Service) AddPreparedSizes(torrents ...*dto.TorrentEntity) {
	usage := r.storageUsage()

	for _, torrent := range torrents {
		hash := torrent.InfoHash.String()
		torrent.PreparedSize = usage.torrents[hash]
		torrent.PreparedSizePending = usage.measuredAt.IsZero()

		for _, file := range torrent.FileHashMap {
			file.PreparedSize = usage.files[hash+"/"+file.PathHash]
		}
	}
}

func preparedDirectoryUsage(ctx context.Context, directory string) (preparedUsage, error) {
	usage := preparedUsage{torrents: make(map[string]convutils.Byte), files: make(map[string]convutils.Byte)}

	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
		ctxErr := ctx.Err()
		if ctxErr != nil {
			return errors.Wrap(ctxErr, "stop measuring prepared media")
		}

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

	file, asset, ok := strings.Cut(remainder, "/")
	if ok {
		key := hash + "/" + file
		r.files[key] += size
		r.addTrack(key, asset, int64(size))
	}
}

func (r *preparedUsage) addTrack(key, asset string, size int64) {
	asset, ok := strings.CutPrefix(asset, playbackFolder+"/")
	if !ok || !strings.HasSuffix(asset, ".m4s") {
		return
	}

	profile, name, nested := strings.Cut(asset, "/")
	if !nested {
		profile, name = "", asset
	} else if !validProfile(profile) {
		return
	}

	stem, ok := strings.CutPrefix(name, "segment-")
	if !ok || strings.Contains(stem, "/") {
		return
	}

	last := strings.LastIndexByte(stem, '-')
	if last < 0 {
		return
	}

	track := stem[:last]
	if track != "video" && !strings.HasPrefix(track, "audio-") {
		return
	}

	if r.tracks == nil {
		r.tracks = make(map[string]map[string]int64)
	}

	if r.tracks[key] == nil {
		r.tracks[key] = make(map[string]int64)
	}

	if profile != "" {
		track = profile + "/" + track
	}

	r.tracks[key][track] += size
}

func (r *Service) invalidatePreparedSize() {
	select {
	case r.preparedUsageChanged <- struct{}{}:
	default:
	}
}
