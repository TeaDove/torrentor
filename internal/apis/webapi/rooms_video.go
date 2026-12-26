package webapi

import (
	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

func (r *Presentation) roomVideoReady(video *roomVideo) error {
	file, err := r.findRoomVideo(*video)
	if err != nil {
		return errors.WithStack(err)
	}

	video.title = file.Name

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

func (r *Presentation) changeRoomVideo(c fiber.Ctx) error {
	type changeRequest struct {
		File     string  `json:"file"`
		Revision *uint64 `json:"revision"`
	}

	request, err := readAuthJSON[changeRequest](c)
	if err != nil {
		return errors.WithStack(err)
	}

	if request.File == "" || request.Revision == nil {
		return fiber.ErrBadRequest
	}

	room := fiber.Locals[roomAccess](c, roomAccessKey{}).room
	current := room.currentVideo()

	if current.pathHash == request.File {
		return c.SendStatus(fiber.StatusNoContent)
	}

	file, err := r.findRoomVideo(current)
	if err != nil {
		return errors.WithStack(err)
	}

	previous, next := adjacentVideos(file)
	if (previous == nil || previous.PathHash != request.File) && (next == nil || next.PathHash != request.File) {
		return fiber.ErrConflict
	}

	target := roomVideo{hash: current.hash, pathHash: request.File}

	err = r.roomVideoReady(&target)
	if err != nil {
		return errors.WithStack(err)
	}

	err = room.changeVideo(target, *request.Revision)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) watchRoomVideo(c fiber.Ctx, room *watchRoom) error {
	file, err := r.findRoomVideo(room.currentVideo())
	if err != nil {
		return errors.WithStack(err)
	}

	return r.sendWatchVideo(c, file, room)
}
