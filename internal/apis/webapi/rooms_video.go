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

func (r *Presentation) watchRoomVideo(c fiber.Ctx, room *watchRoom) error {
	file, err := r.findRoomVideo(room.video)
	if err != nil {
		return errors.WithStack(err)
	}

	return r.sendWatchVideo(c, file, room)
}
