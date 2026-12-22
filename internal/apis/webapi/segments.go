package webapi

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/contrib/v3/websocket"
	"github.com/gofiber/fiber/v3"
)

func (r *Presentation) segmentSocket(ctx context.Context) fiber.Handler {
	return func(c fiber.Ctx) error {
		if !r.sameOrigin(c, c.Get(fiber.HeaderOrigin)) {
			return fiber.ErrForbidden
		}

		access := fiber.Locals[roomAccess](c, roomAccessKey{})
		if access.room != nil {
			room := access.room

			return r.serveSegments(ctx, c, room.video, func() bool {
				return r.rooms.get(room.id) == room
			})
		}

		hash, err := getInfoHashParams(c)
		if err != nil {
			return errors.WithStack(err)
		}

		video := roomVideo{hash: hash, pathHash: c.Params("pathHash")}
		token := c.Cookies(r.sessionCookieName())

		return r.serveSegments(ctx, c, video, func() bool {
			_, err := r.authService.SessionProfile(ctx, token)

			return err == nil
		})
	}
}

func (r *Presentation) serveSegments(ctx context.Context, c fiber.Ctx, video roomVideo, authorized func() bool) error {
	return websocket.New(func(conn *websocket.Conn) {
		defer conn.Close()
		conn.SetReadLimit(64)

		for ctx.Err() == nil {
			err := conn.SetReadDeadline(time.Now().Add(time.Minute))
			if err != nil {
				return
			}

			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}

			profile, name, valid := videoSegment(string(data))
			if kind != websocket.TextMessage || !valid || ctx.Err() != nil || !authorized() {
				closeRoomSocket(conn, 1008, "Segment request denied")

				return
			}

			path, ok := r.torrentorService.PlaybackAsset(video.hash, video.pathHash, profile, name)
			if !ok || writeVideoSegment(conn, path) != nil {
				return
			}
		}
	})(c)
}

func videoSegment(request string) (string, string, bool) {
	profile, name, found := strings.Cut(request, "/")
	if !found {
		profile, name = "", request
	} else if profile != "50" && profile != "80" {
		return "", "", false
	}

	number, prefix := strings.CutPrefix(name, "segment-video-")
	number, suffix := strings.CutSuffix(number, ".m4s")

	return profile, name, prefix && suffix && len(number) >= 6 && strings.Trim(number, "0123456789") == ""
}

func writeVideoSegment(conn *websocket.Conn, path string) error {
	const maxSegmentBytes = 16 << 20

	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return errors.Wrap(err, "open HLS segment")
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return errors.Wrap(err, "read HLS segment size")
	}

	if info.Size() <= 0 || info.Size() > maxSegmentBytes {
		return errors.New("unsupported HLS segment size")
	}

	err = conn.SetWriteDeadline(time.Now().Add(time.Minute))
	if err != nil {
		return errors.Wrap(err, "set segment deadline")
	}

	writer, err := conn.NextWriter(websocket.BinaryMessage)
	if err != nil {
		return errors.Wrap(err, "open segment writer")
	}

	_, err = io.CopyN(writer, file, info.Size())
	if err != nil {
		return errors.Wrap(err, "send HLS segment")
	}

	return errors.Wrap(writer.Close(), "finish HLS segment")
}
