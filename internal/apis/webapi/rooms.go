package webapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/services/authservice"
)

const roomCookie = "torrentor_watch_room"

type roomAccess struct {
	room     *watchRoom
	host     bool
	nickname string
	signedIn bool
}

type roomAccessKey struct{}

func (r *Presentation) registerRoomRoutes(ctx context.Context, site fiber.Router) {
	site.Post("/api/rooms", r.requireMutationOrigin, r.requireSession, r.createRoom)
	rooms := site.Group("/rooms", r.requireMutationOrigin)
	rooms.Get("/:room", r.roomPage)
	rooms.Post("/:room/join", r.joinRoom)
	rooms.Get("/:room/sync", r.roomAccess, func(c fiber.Ctx) error { return r.roomSocket(ctx, c) })
	rooms.Get("/:room/access", r.roomAccess, func(c fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) })
	rooms.Put("/:room/state", r.requireSession, r.requireRoomHost, r.updateRoom)
	rooms.Delete("/:room", r.requireSession, r.endRoom)
	rooms.Get("/:room/file", r.roomAccess, sandboxFileResponse, r.roomFile)
	rooms.Get("/:room/playback", r.roomAccess, r.roomPlayback)
	rooms.Get("/:room/playback/segments", r.roomAccess, r.segmentSocket(ctx))
	rooms.Get("/:room/playback/media/:asset", r.roomAccess, sandboxFileResponse, r.roomPlaybackAsset)
	rooms.Get("/:room/playback/media/:profile/:asset", r.roomAccess, sandboxFileResponse, r.roomPlaybackAsset)
	rooms.Get("/:room/playback/subtitles/:subtitleHash", r.roomAccess, sandboxFileResponse, r.roomSubtitle)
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

	err = r.roomVideoReady(video)
	if err != nil {
		return errors.WithStack(err)
	}

	room, err := r.rooms.create(r.roomOwner(c), video, request.Position)
	if err != nil {
		return errors.WithStack(err)
	}

	err = r.confirmRoomSource(c, room)
	if err != nil {
		return errors.WithStack(err)
	}

	return c.JSON(fiber.Map{"path": room.path()})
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

	_, err = r.findRoomVideo(room.video)
	if err != nil {
		r.rooms.end(room)

		return errors.WithStack(err)
	}

	return nil
}

func (r *Presentation) roomPage(c fiber.Ctx) error {
	room := r.rooms.get(c.Params("room"))
	if room == nil {
		return fiber.ErrNotFound
	}

	access, err := r.getRoomAccess(c, room)
	if err != nil {
		return authenticationFailure(c, err)
	}

	if access.host || access.nickname != "" {
		return r.watchRoomVideo(c, access)
	}

	return sendHTML(c, r.renderHTML(roomJoinHTML, "{{join_path}}", html.EscapeString(room.path()+"/join")))
}

func (r *Presentation) joinRoom(c fiber.Ctx) error {
	type joinRoomRequest struct {
		Invitation string `json:"invitation"`
		Nickname   string `json:"nickname"`
	}

	c.Set(fiber.HeaderCacheControl, noStore)

	request, err := readAuthJSON[joinRoomRequest](c)
	if err != nil {
		return errors.WithStack(err)
	}

	room := r.rooms.get(c.Params("room"))
	if room == nil || subtle.ConstantTimeCompare([]byte(request.Invitation), []byte(room.invitation)) != 1 {
		return fiber.ErrNotFound
	}

	nickname := strings.TrimSpace(request.Nickname)
	if nickname == "" || utf8.RuneCountInString(nickname) > 32 || strings.ContainsFunc(nickname, unicode.IsControl) {
		return fiber.NewError(fiber.StatusBadRequest, "enter a nickname of up to 32 characters")
	}

	encoded := base64.RawURLEncoding.EncodeToString([]byte(nickname))
	c.Cookie(&fiber.Cookie{
		Name:     r.roomCookieName(),
		Value:    encoded + "." + room.signGuest(encoded),
		Path:     r.basePath + "/" + room.path(),
		Expires:  room.expires,
		HTTPOnly: true,
		Secure:   r.secureCookies,
		SameSite: fiber.CookieSameSiteLaxMode,
	})

	return c.SendStatus(fiber.StatusNoContent)
}

func (r *Presentation) getRoomAccess(c fiber.Ctx, room *watchRoom) (roomAccess, error) {
	access := roomAccess{room: room, nickname: room.guestName(c.Cookies(r.roomCookieName()))}
	token := c.Cookies(r.sessionCookieName())

	if token == "" || (access.nickname == "" && r.roomOwner(c) != room.owner) {
		return access, nil
	}

	profile, err := r.authService.SessionProfile(c.Context(), token)
	if errors.Is(err, authservice.ErrInvalidSession) {
		return access, nil
	}

	if err != nil {
		return roomAccess{}, errors.WithStack(err)
	}

	fiber.Locals(c, sessionProfileKey{}, profile)

	access.signedIn = true
	access.host = r.roomOwner(c) == room.owner

	return access, nil
}

func (r *Presentation) roomAccess(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, noStore)

	room := r.rooms.get(c.Params("room"))
	if room == nil {
		return fiber.ErrNotFound
	}

	access, err := r.getRoomAccess(c, room)
	if err != nil {
		return authenticationFailure(c, err)
	}

	if !access.host && access.nickname == "" {
		return fiber.ErrForbidden
	}

	fiber.Locals(c, roomAccessKey{}, access)

	return c.Next()
}

func (r *Presentation) requireRoomHost(c fiber.Ctx) error {
	room := r.rooms.get(c.Params("room"))
	if room == nil {
		return fiber.ErrNotFound
	}

	if room.owner != r.roomOwner(c) {
		return fiber.ErrForbidden
	}

	fiber.Locals(c, roomAccessKey{}, roomAccess{room: room, host: true, signedIn: true})

	return c.Next()
}

func (*Presentation) updateRoom(c fiber.Ctx) error {
	state, err := readAuthJSON[roomPlayback](c)
	if err != nil {
		return errors.WithStack(err)
	}

	if !validRoomPosition(state.Position) || state.Rate < 0.25 || state.Rate > 4 || state.Revision == 0 {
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
		if room.owner != r.roomOwner(c) {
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

func (r *watchRoom) signGuest(encoded string) string {
	signer := hmac.New(sha256.New, []byte(r.guestKey))
	signer.Write([]byte(encoded))

	return hex.EncodeToString(signer.Sum(nil))
}

func (r *watchRoom) guestName(cookie string) string {
	encoded, signature, ok := strings.Cut(cookie, ".")
	if !ok || !hmac.Equal([]byte(r.signGuest(encoded)), []byte(signature)) {
		return ""
	}

	nickname, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}

	return string(nickname)
}
