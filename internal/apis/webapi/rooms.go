package webapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"html"
	"strconv"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/services/authservice"
)

const roomCookie = "torrentor_watch_room"

type roomAccess struct {
	room     *watchRoom
	nickname string
}

type roomAccessKey struct{}

func (r *Presentation) registerRoomRoutes(ctx context.Context, site fiber.Router) {
	site.Get("/api/rooms", r.requireSession, r.listRooms)
	site.Post("/api/rooms", r.requireMutationOrigin, r.requireSession, r.createRoom)
	rooms := site.Group("/rooms", r.requireMutationOrigin)
	rooms.Get("/:room", r.requirePage, r.roomPage)
	rooms.Use(r.requireSession)
	rooms.Post("/:room/join", r.joinRoom)
	rooms.Get("/:room/sync", r.roomAccess, func(c fiber.Ctx) error { return r.roomSocket(ctx, c) })
	rooms.Get("/:room/access", r.roomAccess, func(c fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) })
	rooms.Put("/:room/state", r.roomAccess, r.updateRoom)
	rooms.Put("/:room/video", r.roomAccess, r.changeRoomVideo)
	rooms.Delete("/:room", r.endRoom)
}

func (r *Presentation) listRooms(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, noStore)

	return c.JSON(r.rooms.active())
}

func (r *Presentation) createRoom(c fiber.Ctx) error {
	type createRoomRequest struct {
		Torrent  string  `json:"torrent"`
		File     string  `json:"file"`
		Position float64 `json:"position"`
	}

	request, err := readAuthJSON[createRoomRequest](c)
	if err != nil {
		return errors.WithStack(err)
	}

	var video roomVideo

	err = video.hash.FromHexString(request.Torrent)
	if err != nil || !validRoomPosition(request.Position) {
		return fiber.ErrBadRequest
	}

	video.pathHash = request.File

	err = r.roomVideoReady(&video)
	if err != nil {
		return errors.WithStack(err)
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	room, err := r.rooms.create(r.roomOwner(c), profile.Nickname, video, request.Position)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.confirmRoomSource(c, room)
	if err != nil {
		return errors.WithStack(err)
	}

	c.Set(fiber.HeaderCacheControl, noStore)

	return c.JSON(fiber.Map{"path": room.path(), "invitation": room.invitation})
}

func (r *Presentation) confirmRoomSource(c fiber.Ctx, room *watchRoom) error {
	_, err := r.authService.SessionProfile(c.Context(), c.Cookies(r.sessionCookieName()))
	if errors.Is(err, authservice.ErrInvalidSession) {
		r.rooms.end(room)

		return fiber.ErrUnauthorized
	}

	if err != nil {
		r.rooms.end(room)

		return authenticationFailure(c, err)
	}

	_, err = r.findRoomVideo(room.currentVideo())
	if err != nil {
		r.rooms.end(room)

		return errors.WithStack(err)
	}

	return nil
}

func (r *Presentation) roomPage(c fiber.Ctx) error {
	room := r.rooms.get(c.Params("room"))
	if room == nil {
		return sendHTML(c.Status(fiber.StatusNotFound), r.renderHTML(roomJoinHTML, "{{join_path}}", ""))
	}

	if r.hasRoomAccess(c, room) {
		return r.watchRoomVideo(c, room)
	}

	return sendHTML(c, r.renderHTML(roomJoinHTML, "{{join_path}}", html.EscapeString(room.path()+"/join")))
}

func (r *Presentation) joinRoom(c fiber.Ctx) error {
	type joinRoomRequest struct {
		Invitation string `json:"invitation"`
	}

	c.Set(fiber.HeaderCacheControl, noStore)

	request, err := readAuthJSON[joinRoomRequest](c)
	if err != nil {
		return errors.WithStack(err)
	}

	room := r.rooms.get(c.Params("room"))
	if room == nil || !room.canJoin(request.Invitation) {
		return fiber.ErrNotFound
	}

	c.Set("X-Playback-Delay-Ms", strconv.FormatInt(room.reserveJoin(time.Now()).Milliseconds(), 10))
	c.Cookie(&fiber.Cookie{
		Name:     r.roomCookieName(),
		Value:    room.memberToken(r.roomOwner(c)),
		Path:     r.basePath + "/" + room.path(),
		Expires:  room.expires,
		HTTPOnly: true,
		Secure:   r.secureCookies,
		SameSite: fiber.CookieSameSiteLaxMode,
	})

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *watchRoom) canJoin(invitation string) bool {
	if invitation == "" {
		_, active := r.listing()

		return active
	}

	return subtle.ConstantTimeCompare([]byte(invitation), []byte(r.invitation)) == 1
}

func (r *Presentation) hasRoomAccess(c fiber.Ctx, room *watchRoom) bool {
	session := r.roomOwner(c)
	return room.owner == session || hmac.Equal([]byte(c.Cookies(r.roomCookieName())), []byte(room.memberToken(session)))
}

func (r *Presentation) roomAccess(c fiber.Ctx) error {
	room := r.rooms.get(c.Params("room"))
	if room == nil {
		return fiber.ErrNotFound
	}

	if !r.hasRoomAccess(c, room) {
		return fiber.ErrForbidden
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})
	fiber.Locals(c, roomAccessKey{}, roomAccess{room: room, nickname: profile.Nickname})

	return c.Next()
}

func (*Presentation) updateRoom(c fiber.Ctx) error {
	state, err := readAuthJSON[roomPlayback](c)
	if err != nil {
		return errors.WithStack(err)
	}

	if !validRoomPosition(state.Position) || state.Rate < 0.25 || state.Rate > 4 || state.Revision == 0 ||
		(state.Playing && state.Ended) {
		return fiber.ErrBadRequest
	}

	room := fiber.Locals[roomAccess](c, roomAccessKey{}).room

	err = room.update(state)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) endRoom(c fiber.Ctx) error {
	room := r.rooms.get(c.Params("room"))
	if room != nil {
		if !r.hasRoomAccess(c, room) {
			return fiber.ErrForbidden
		}

		r.rooms.end(room)
	}

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) endSessionRooms(c fiber.Ctx) {
	if c.Cookies(r.sessionCookieName()) == "" {
		return
	}

	owner := r.roomOwner(c)
	r.rooms.endMatching(func(room *watchRoom) bool { return room.owner == owner })
}

func (r *Presentation) roomOwner(c fiber.Ctx) [sha256.Size]byte {
	return sha256.Sum256([]byte(c.Cookies(r.sessionCookieName())))
}

func (r *Presentation) roomCookieName() string {
	if r.secureCookies {
		return "__Secure-" + roomCookie
	}

	return roomCookie
}

func (r *watchRoom) path() string {
	return "rooms/" + r.id
}

func (r *watchRoom) memberToken(session [sha256.Size]byte) string {
	signer := hmac.New(sha256.New, []byte(r.memberKey))
	signer.Write(session[:])

	return hex.EncodeToString(signer.Sum(nil))
}
