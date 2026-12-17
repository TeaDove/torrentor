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

	return websocket.New(func(conn *websocket.Conn) {
		serveRoomSocket(ctx, conn, access)
	})(c)
}

func serveRoomSocket(ctx context.Context, conn *websocket.Conn, access roomAccess) {
	defer conn.Close()

	room := access.room
	viewer := access.nickname

	if access.host {
		viewer = ""
	}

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

	for {
		snapshot, changed, open := room.snapshot()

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
		}
	}
}

func closeRoomSocket(conn *websocket.Conn, code int, reason string) {
	message := websocket.FormatCloseMessage(code, reason)
	_ = conn.WriteControl(websocket.CloseMessage, message, time.Now().Add(time.Second))
}
