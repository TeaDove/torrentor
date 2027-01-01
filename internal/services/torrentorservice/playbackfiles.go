package torrentorservice

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"golang.org/x/text/language"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/ffmpegservice"
)

const sidecarLimit = 8 * 1024 * 1024

func (r *Service) PlaybackAsset(hash metainfo.Hash, pathHash, profile, name string) (string, bool) {
	if profile != "" && !validProfile(profile) {
		return "", false
	}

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
	if !ok || !file.IsVideo() || !file.Completed {
		return "", false
	}

	switch filepath.Ext(name) {
	case ".m3u8", ".m4s", ".mp4", ".vtt":
		return filepath.Join(playbackDirectory(file), profile, name), true
	default:
		return "", false
	}
}

func (r *Service) PlaybackSidecar(ctx context.Context, file *dto.FileEntity, pathHash string) ([]byte, error) {
	if !file.IsVideo() || !file.Completed {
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

func (r *Service) PlaybackMaster(hash metainfo.Hash, pathHash, video, audio string) ([]byte, error) {
	torrent, ok := r.GetTorrentByInfoHash(hash)
	if !ok {
		return nil, ErrDownloadNotFound
	}

	file := torrent.FileHashMap[pathHash]
	if file == nil {
		return nil, ErrFileNotFound
	}

	tracks, err := r.readyTracks(file, video, audio)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return ffmpegservice.MasterPlaylist(playbackDirectory(file), video, audio, tracks)
}

func (r *Service) TVStream(file *dto.FileEntity, video, audio, track string) (*ffmpegservice.TVStream, error) {
	tracks, err := r.readyTracks(file, video, audio)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	valid := len(tracks) == 0 && track == ""

	for _, choice := range tracks {
		if choice.ID == track && choice.Available {
			valid = true
			break
		}
	}

	if !valid {
		return nil, ErrInvalidPlaybackProfile
	}

	return ffmpegservice.NewTVStream(playbackDirectory(file), video, audio, track)
}

func (r *Service) readyTracks(file *dto.FileEntity, video, audio string) ([]dto.MediaTrack, error) {
	if (video != "" && video != VideoReduced && video != VideoSaver) || (audio != "" && audio != AudioMono) {
		return nil, ErrInvalidPlaybackProfile
	}

	playback, err := r.Playback(file)
	if err != nil {
		return nil, errors.Wrap(err, "get playback for HLS master")
	}

	if playback.State != PlaybackReady || playback.Media == nil {
		return nil, ErrPlaybackUnavailable
	}

	for _, variant := range []string{video, audio} {
		if variant != "" && playback.Profiles[variant].State != PlaybackReady {
			return nil, ErrPlaybackUnavailable
		}
	}

	return playback.Media.Audio, nil
}
