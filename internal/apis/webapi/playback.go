package webapi

import (
	"path/filepath"

	"github.com/anacrolix/torrent/metainfo"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/authservice"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

type playbackResponse struct {
	torrentorservice.Playback
	Preferences authservice.PlaybackPreferences `json:"preferences"`
}

func (r *Presentation) playbackStatus(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	playback, err := r.torrentorService.Playback(file)
	if err != nil {
		return playbackError(err)
	}

	return r.sendPlayback(c, file, playback)
}

func (r *Presentation) startPlayback(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	playback, err := r.torrentorService.StartPlaybackProfile(
		c.Context(), file, c.Query("profile"), c.Query("retry") == "true",
	)
	if err != nil {
		return playbackError(err)
	}

	return r.sendPlayback(c, file, playback)
}

func (r *Presentation) sendPlayback(c fiber.Ctx, file *dto.FileEntity, playback torrentorservice.Playback) error {
	response := playbackResponse{Playback: playback}

	if playback.State == torrentorservice.PlaybackReady {
		profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

		preferences, err := r.authService.PlaybackPreferences(
			c.Context(), profile.Nickname, file.Torrent.InfoHash.String(), file.PathHash,
		)
		if err != nil {
			return authenticationFailure(c, err)
		}

		response.Preferences = preferences
	}

	return c.JSON(response)
}

func (r *Presentation) savePlaybackChoice(c fiber.Ctx) error {
	choice, err := readAuthJSON[authservice.PlaybackChoice](c)
	if err != nil {
		return errors.WithStack(err)
	}

	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	playback, err := r.torrentorService.Playback(file)
	if err != nil {
		return playbackError(err)
	}

	if playback.State != torrentorservice.PlaybackReady {
		return fiber.NewError(fiber.StatusConflict, "playback is not ready")
	}

	audioLanguage, audioOK := playbackTrackLanguage(playback.Media.Audio, choice.Audio, len(playback.Media.Audio) == 0)
	subtitleLanguage, subtitleOK := playbackTrackLanguage(playback.Media.Subtitles, choice.Subtitle, true)

	if !audioOK || !subtitleOK {
		return fiber.NewError(fiber.StatusBadRequest, "invalid playback track")
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	err = r.authService.SavePlaybackChoice(
		c.Context(), profile.Nickname, file.Torrent.InfoHash.String(), file.PathHash, choice, audioLanguage, subtitleLanguage,
	)
	if err != nil {
		return authenticationFailure(c, err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func playbackTrackLanguage(tracks []dto.MediaTrack, id string, optional bool) (string, bool) {
	if id == "" {
		return "", optional
	}

	for _, track := range tracks {
		if track.ID == id && track.Available {
			return track.Language, true
		}
	}

	return "", false
}

func (r *Presentation) playbackAsset(c fiber.Ctx) error {
	hash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	return r.sendPlaybackAsset(c, hash, c.Params("pathHash"))
}

func (r *Presentation) sendPlaybackAsset(c fiber.Ctx, hash metainfo.Hash, pathHash string) error {
	asset := c.Params("asset")
	profile := c.Params("profile")
	video, audio := c.Query("video"), c.Query("audio")

	if asset == "master.m3u8" && profile == "" && (video != "" || audio != "") {
		master, err := r.torrentorService.PlaybackMaster(hash, pathHash, video, audio)
		if err != nil {
			return playbackError(err)
		}

		c.Set(fiber.HeaderContentType, "application/vnd.apple.mpegurl")
		c.Set(fiber.HeaderCacheControl, noStore)

		return c.Send(master)
	}

	path, ok := r.torrentorService.PlaybackAsset(hash, pathHash, profile, asset)
	if !ok {
		return fiber.ErrNotFound
	}

	err := c.SendFile(path, fiber.SendFile{ByteRange: true})
	if err != nil {
		return errors.WithStack(err)
	}

	switch filepath.Ext(path) {
	case ".m3u8":
		c.Set(fiber.HeaderContentType, "application/vnd.apple.mpegurl")
	case ".vtt":
		c.Set(fiber.HeaderContentType, "text/vtt; charset=utf-8")
	default:
		c.Set(fiber.HeaderContentType, "video/mp4")
	}

	return nil
}

func (r *Presentation) playbackSubtitle(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	return r.sendPlaybackSubtitle(c, file)
}

func (r *Presentation) sendPlaybackSubtitle(c fiber.Ctx, file *dto.FileEntity) error {
	content, err := r.torrentorService.PlaybackSidecar(c.Context(), file, c.Params("subtitleHash"))
	if err != nil {
		return playbackError(err)
	}

	c.Set(fiber.HeaderContentType, "text/vtt; charset=utf-8")

	return c.Send(content)
}

func playbackError(err error) error {
	switch {
	case errors.Is(err, torrentorservice.ErrDownloadNotFound):
		return fiber.NewError(fiber.StatusNotFound, torrentNotFoundMessage)
	case errors.Is(err, torrentorservice.ErrFileNotFound):
		return fiber.NewError(fiber.StatusNotFound, "subtitle file not found")
	case errors.Is(err, torrentorservice.ErrInvalidPlaybackProfile):
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	case errors.Is(err, torrentorservice.ErrPlaybackUnavailable):
		return fiber.NewError(fiber.StatusConflict, torrentorservice.ErrPlaybackUnavailable.Error())
	default:
		return errors.Wrap(err, "serve playback")
	}
}

func (r *Presentation) saveSubtitleDelay(c fiber.Ctx) error {
	type subtitleDelayRequest struct {
		Subtitle string `json:"subtitle"`
		DelayMs  *int   `json:"delayMs"`
	}

	request, err := readAuthJSON[subtitleDelayRequest](c)
	if err != nil {
		return errors.WithStack(err)
	}

	if request.DelayMs == nil || *request.DelayMs < -authservice.MaxSubtitleDelay ||
		*request.DelayMs > authservice.MaxSubtitleDelay {
		return fiber.NewError(fiber.StatusBadRequest, "subtitle delay is out of range")
	}

	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	playback, err := r.torrentorService.Playback(file)
	if err != nil {
		return playbackError(err)
	}

	if playback.State != torrentorservice.PlaybackReady {
		return fiber.NewError(fiber.StatusConflict, "playback is not ready")
	}

	_, available := playbackTrackLanguage(playback.Media.Subtitles, request.Subtitle, false)
	if !available {
		return fiber.NewError(fiber.StatusBadRequest, "invalid subtitle track")
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	err = r.authService.SaveSubtitleDelay(
		c.Context(), profile.Nickname, file.Torrent.InfoHash.String(), file.PathHash, request.Subtitle, *request.DelayMs,
	)
	if err != nil {
		return authenticationFailure(c, err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}
