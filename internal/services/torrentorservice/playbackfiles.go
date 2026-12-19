package torrentorservice

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"golang.org/x/text/language"

	"github.com/teadove/torrentor/internal/dto"
)

const sidecarLimit = 8 * 1024 * 1024

func (r *Service) PlaybackAsset(hash metainfo.Hash, pathHash, name string) (string, bool) {
	if !filepath.IsLocal(name) || name != filepath.Base(name) {
		return "", false
	}

	r.hashToTorrentMu.RLock()
	defer r.hashToTorrentMu.RUnlock()

	download := r.hashToTorrent[hash]
	if download == nil || download.removing {
		return "", false
	}

	file, ok := download.entity.FileHashMap[pathHash]
	if !ok || file.PlaybackFormat() == "" || !file.Completed {
		return "", false
	}

	switch filepath.Ext(name) {
	case ".m3u8", ".m4s", ".mp4", ".vtt":
		return filepath.Join(playbackDirectory(file), name), true
	default:
		return "", false
	}
}

func (r *Service) PlaybackSidecar(ctx context.Context, file *dto.FileEntity, pathHash string) ([]byte, error) {
	if file.PlaybackFormat() == "" || !file.Completed {
		return nil, ErrPlaybackUnavailable
	}

	candidate, ok := file.Torrent.FileHashMap[pathHash]
	if !ok || !candidate.Completed || candidate.Size > sidecarLimit {
		return nil, ErrFileNotFound
	}

	format := sidecarFormat(candidate.Name)
	if format == "" {
		return nil, ErrFileNotFound
	}

	content, err := r.ffmpegService.ConvertSidecar(ctx, candidate.Location(), format)
	if err != nil {
		return nil, errors.Wrap(err, "read playback sidecar")
	}

	return content, nil
}

func sidecarFormat(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".srt":
		return "srt"
	case ".ass", ".ssa":
		return "ass"
	case ".vtt":
		return "webvtt"
	default:
		return ""
	}
}

func matchingSidecars(video *dto.FileEntity) []dto.MediaTrack {
	tracks := make([]dto.MediaTrack, 0)
	stem := strings.ToLower(video.NameWithoutExt())

	for _, candidate := range video.Torrent.FlatFiles() {
		if !candidate.Completed || candidate.Size > sidecarLimit || sidecarFormat(candidate.Name) == "" {
			continue
		}

		title := candidate.NameWithoutExt()
		matched := strings.EqualFold(title, stem) || strings.HasPrefix(strings.ToLower(title), stem+".")
		suffix := strings.TrimPrefix(strings.ToLower(title), stem+".")

		tag, err := language.Parse(suffix)
		if err != nil {
			tag = language.Und
		}

		lang := tag.String()
		if lang == "und" || !matched {
			lang = ""
		}

		tracks = append(tracks, dto.MediaTrack{
			ID: "file-" + candidate.PathHash, Language: lang, Title: candidate.Path,
			Default: matched, Available: true, External: true,
		})
	}

	return tracks
}
