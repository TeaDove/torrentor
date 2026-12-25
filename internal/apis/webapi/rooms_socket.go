package webapi

import (
	"context"
	"time"

	"github.com/gofiber/contrib/v3/websocket"
	"github.com/gofiber/fiber/v3"
)

func (r *Presentation) roomSocket(ctx context.Context, c fiber.Ctx) error {
	if !r.sameOrigin(c, c.Get(fiber.HeaderOrigin)) {
		return fiber.ErrForbidden
	}

	access := fiber.Locals[roomAccess](c, roomAccessKey{})
	token := c.Cookies(r.sessionCookieName())

	return websocket.New(func(conn *websocket.Conn) {
		r.serveRoomSocket(ctx, conn, access, token)
	})(c)
}

func (r *Presentation) serveRoomSocket(ctx context.Context, conn *websocket.Conn, access roomAccess, token string) {
	defer conn.Close()

	room := access.room
	viewer := access.nickname

	if !room.connect(viewer) {
		closeRoomSocket(conn, 1013, "Room is full")

		return
	}

	defer room.disconnect(viewer)

	disconnected := make(chan struct{})

	conn.SetReadLimit(512)

	go func() {
		defer close(disconnected)

		_, _, _ = conn.ReadMessage()
	}()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	var file string

	for {
		snapshot, changed, open := room.snapshot()
		if file != "" && file != snapshot.File {
			snapshot.DelayMs = room.reserveJoin(time.Now()).Milliseconds()
		}

		file = snapshot.File

		err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err != nil {
			return
		}

		if !open {
			closeRoomSocket(conn, 1000, "Room ended")

			return
		}

		err = conn.WriteJSON(snapshot)
		if err != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-disconnected:
			return
		case <-changed:
		case <-ticker.C:
			_, err = r.authService.SessionProfile(ctx, token)
			if err != nil {
				closeRoomSocket(conn, 1008, "Sign in again")

				return
			}
		}
	}
}

func closeRoomSocket(conn *websocket.Conn, code int, reason string) {
	message := websocket.FormatCloseMessage(code, reason)
	_ = conn.WriteControl(websocket.CloseMessage, message, time.Now().Add(time.Second))
}
