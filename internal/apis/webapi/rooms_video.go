package webapi

import (
	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

func (r *Presentation) roomVideoReady(video roomVideo) error {
	file, err := r.findRoomVideo(video)
	if err != nil {
		return errors.WithStack(err)
	}

	if file.PlaybackFormat() == "" {
		return nil
	}

	playback, err := r.torrentorService.Playback(file)
	if err != nil {
		return playbackError(err)
	}

	if playback.State != torrentorservice.PlaybackReady {
		return fiber.NewError(fiber.StatusConflict, "playback is not ready")
	}

	return nil
}

func (r *Presentation) findRoomVideo(video roomVideo) (*dto.FileEntity, error) {
	file, err := r.findFile(video.hash, video.pathHash)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	err = validateWatchFile(file)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return file, nil
}

func (r *Presentation) watchRoomVideo(c fiber.Ctx, access roomAccess) error {
	file, err := r.findRoomVideo(access.room.video)
	if err != nil {
		return errors.WithStack(err)
	}

	return r.sendWatchVideo(c, file, access)
}

func (r *Presentation) roomFile(c fiber.Ctx) error {
	video := fiber.Locals[roomAccess](c, roomAccessKey{}).room.video

	file, err := r.findRoomVideo(video)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.SendFile(file.Location(), fiber.SendFile{ByteRange: true})
}

func (r *Presentation) roomPlayback(c fiber.Ctx) error {
	video := fiber.Locals[roomAccess](c, roomAccessKey{}).room.video

	file, err := r.findRoomVideo(video)
	if err != nil {
		return errors.WithStack(err)
	}

	var playback torrentorservice.Playback
	if c.Method() == fiber.MethodPut {
		playback, err = r.torrentorService.StartPlaybackProfile(
			c.Context(), file, c.Query("profile"), c.Query("retry") == "true",
		)
	} else {
		playback, err = r.torrentorService.Playback(file)
	}

	if err != nil {
		return playbackError(err)
	}

	return c.JSON(playbackResponse{Playback: playback})
}

func (r *Presentation) roomPlaybackAsset(c fiber.Ctx) error {
	video := fiber.Locals[roomAccess](c, roomAccessKey{}).room.video

	return r.sendPlaybackAsset(c, video.hash, video.pathHash)
}

func (r *Presentation) roomSubtitle(c fiber.Ctx) error {
	video := fiber.Locals[roomAccess](c, roomAccessKey{}).room.video

	file, err := r.findRoomVideo(video)
	if err != nil {
		return errors.WithStack(err)
	}

	return r.sendPlaybackSubtitle(c, file)
}
