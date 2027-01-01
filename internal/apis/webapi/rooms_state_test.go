package webapi

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"

	"github.com/teadove/torrentor/internal/dto"
)

func TestWatchRoomRetriesAndRevocation(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}
	owner := sha256.Sum256([]byte("room host"))
	video := roomVideo{pathHash: "room video"}

	room, err := store.create(owner, "Host", video, 12)
	require.NoError(t, err)

	repeated, err := store.create(owner, "Host", video, 15)
	require.NoError(t, err)
	require.Same(t, room, repeated)

	require.True(t, room.connect("First"))

	state := roomPlayback{File: video.pathHash, Position: 20, Playing: true, Rate: 1, Revision: 1}
	require.NoError(t, room.update(state))
	require.NoError(t, room.update(roomPlayback{Position: 100, Rate: 1, Revision: 1}))
	require.ErrorIs(t, room.update(roomPlayback{Rate: 1, Revision: 3}), fiber.ErrConflict)

	snapshot, change, open := room.snapshot()
	require.True(t, open)
	require.True(t, snapshot.Playing)
	require.InDelta(t, state.Position, snapshot.Position, 0.1)

	store.end(room)
	<-change
	require.Nil(t, store.get(room.id))
	require.ErrorIs(t, room.update(roomPlayback{Rate: 1, Revision: 2}), fiber.ErrNotFound)
}

func TestMembershipIsScopedToSessionAndRoom(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	first, err := store.create([sha256.Size]byte{}, "Host", roomVideo{pathHash: "first"}, 0)
	require.NoError(t, err)

	second, err := store.create([sha256.Size]byte{}, "Host", roomVideo{pathHash: "second"}, 0)
	require.NoError(t, err)

	session := sha256.Sum256([]byte("login"))
	other := sha256.Sum256([]byte("new login"))

	require.NotEqual(t, first.memberToken(session), first.memberToken(other))
	require.NotEqual(t, first.memberToken(session), second.memberToken(session))
}

func TestWatchRoomViewerPresence(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	room, err := store.create([sha256.Size]byte{}, "Host", roomVideo{}, 0)
	require.NoError(t, err)
	require.True(t, room.connect("Viewer"))
	require.True(t, room.connect("Viewer"))

	snapshot, _, _ := room.snapshot()
	require.Equal(t, []string{"Viewer"}, snapshot.Viewers)

	room.disconnect("Viewer")
	snapshot, _, _ = room.snapshot()
	require.Equal(t, []string{"Viewer"}, snapshot.Viewers)

	room.disconnect("Viewer")
	snapshot, _, _ = room.snapshot()
	require.Empty(t, snapshot.Viewers)
}

func TestWatchRoomPausesWhenLastViewerDisconnects(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	room, err := store.create([sha256.Size]byte{}, "Host", roomVideo{}, 0)
	require.NoError(t, err)
	require.True(t, room.connect("First"))
	require.True(t, room.connect("First"))
	require.True(t, room.connect("Viewer"))
	require.NoError(t, room.update(roomPlayback{Position: 20, Playing: true, Rate: 2, Revision: 1}))

	room.updated = time.Now().Add(-2 * time.Second)
	room.disconnect("First")

	playing, _, open := room.snapshot()
	require.True(t, open)
	require.True(t, playing.Playing)

	room.disconnect("First")
	remaining, changed, _ := room.snapshot()
	require.True(t, remaining.Playing)
	require.Equal(t, []string{"Viewer"}, remaining.Viewers)

	room.disconnect("Viewer")
	select {
	case <-changed:
	default:
		t.Fatal("viewer must be notified that playback paused")
	}

	paused, _, open := room.snapshot()
	require.True(t, open)
	require.False(t, paused.Playing)
	require.GreaterOrEqual(t, paused.Position, playing.Position)
	require.EqualValues(t, 2, paused.Revision)
	require.ErrorIs(t, room.update(roomPlayback{Position: 30, Playing: true, Rate: 1, Revision: 3}), fiber.ErrConflict)
	require.True(t, room.connect("First"))
	require.NoError(t, room.update(roomPlayback{Position: 30, Playing: true, Rate: 1, Revision: 2}))

	reconnected, _, _ := room.snapshot()
	require.False(t, reconnected.Playing)
	require.InDelta(t, paused.Position, reconnected.Position, 0)
	require.NoError(t, room.update(roomPlayback{Position: paused.Position, Playing: true, Rate: 1, Revision: 3}))
}

func TestEndMatchingRoomsNotifiesViewers(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}
	owner := sha256.Sum256([]byte("previous session"))

	currentRoom, err := store.create(owner, "Host", roomVideo{pathHash: "first"}, 0)
	require.NoError(t, err)

	otherRoom, err := store.create([sha256.Size]byte{}, "Host", roomVideo{pathHash: "second"}, 0)
	require.NoError(t, err)

	_, changed, open := currentRoom.snapshot()
	require.True(t, open)

	store.endMatching(func(room *watchRoom) bool { return room.owner == owner })

	select {
	case <-changed:
	default:
		t.Fatal("viewer must be notified that the room ended")
	}

	require.Nil(t, store.get(currentRoom.id))
	require.Same(t, otherRoom, store.get(otherRoom.id))
}

func TestRoomSpreadsSimultaneousJoins(t *testing.T) {
	t.Parallel()

	var room watchRoom

	now := time.Now()

	require.Zero(t, room.reserveJoin(now))
	require.Equal(t, time.Second, room.reserveJoin(now.Add(200*time.Millisecond)))

	require.Equal(t, 2200*time.Millisecond, room.reserveJoin(now.Add(200*time.Millisecond)))

	for range roomConnectionLimit {
		room.reserveJoin(now.Add(time.Second))
	}

	require.Equal(t, 7200*time.Millisecond, room.reserveJoin(now.Add(time.Second)))

	require.Zero(t, room.reserveJoin(now.Add(10*time.Second)))
}

func TestRoomListingFollowsConnectedViewers(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	room, err := store.create([sha256.Size]byte{}, "Host", roomVideo{}, 0)
	require.NoError(t, err)
	require.Empty(t, store.active())
	require.False(t, room.canJoin(""))
	require.True(t, room.canJoin(room.invitation))
	require.True(t, room.connect("Host"))
	require.True(t, room.connect("Guest"))

	require.True(t, room.connect("Guest"))

	listing := []roomListing{{ID: room.id, Creator: "Host", Viewers: 2}}
	require.Equal(t, listing, store.active())
	require.True(t, room.canJoin(""))
	require.False(t, room.canJoin("invalid"))

	room.disconnect("Host")

	listing[0].Viewers = 1
	require.Equal(t, listing, store.active())

	err = room.changeVideo(roomVideo{pathHash: "next", title: "Next episode"}, 0)
	require.NoError(t, err)

	listing[0].Title = "Next episode"
	require.Equal(t, listing, store.active())
	room.disconnect("Guest")
	require.Equal(t, listing, store.active())
	room.disconnect("Guest")
	require.Empty(t, store.active())
	require.False(t, room.canJoin(""))
	require.True(t, room.canJoin(room.invitation))
}

func TestActiveRoomsExcludeExpiredAndEndedRooms(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	first, err := store.create([sha256.Size]byte{}, "Host", roomVideo{pathHash: "first"}, 0)
	require.NoError(t, err)

	second, err := store.create([sha256.Size]byte{}, "Host", roomVideo{pathHash: "second"}, 0)
	require.NoError(t, err)
	require.True(t, first.connect("Guest"))
	require.True(t, second.connect("Guest"))
	require.Len(t, store.active(), 2)

	first.expires = time.Now().Add(-time.Second)

	require.Equal(t, []roomListing{{ID: second.id, Creator: "Host", Viewers: 1}}, store.active())
	store.end(second)
	require.Empty(t, store.active())
}

func TestRoomVideoChangePreservesMembershipAndRejectsLateCommands(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}
	first := roomVideo{pathHash: "first"}
	second := roomVideo{pathHash: "second"}
	room, err := store.create([sha256.Size]byte{}, "Host", first, 20)
	require.NoError(t, err)
	require.True(t, room.connect("Guest"))

	token := room.memberToken(sha256.Sum256([]byte("login")))
	_, changed, _ := room.snapshot()

	require.NoError(t, room.changeVideo(second, 0))
	select {
	case <-changed:
	default:
		t.Fatal("viewers did not receive the new video")
	}

	require.NoError(t, room.changeVideo(second, 0))
	require.NoError(t, room.update(roomPlayback{File: first.pathHash, Position: 90, Rate: 1, Revision: 1}))
	late := roomPlayback{File: first.pathHash, Position: 90, Playing: true, Rate: 1, Revision: 2}
	require.ErrorIs(t, room.update(late), fiber.ErrConflict)
	require.ErrorIs(t, room.changeVideo(first, 0), fiber.ErrConflict)

	snapshot, _, open := room.snapshot()
	require.True(t, open)
	require.Equal(t, "second", snapshot.File)
	require.Equal(t, roomPlayback{File: second.pathHash, Rate: 1, Revision: 1}, snapshot.roomPlayback)
	require.Equal(t, []string{"Guest"}, snapshot.Viewers)
	require.Equal(t, token, room.memberToken(sha256.Sum256([]byte("login"))))
	require.NoError(t, room.changeVideo(first, 1))
	require.Equal(t, first, room.currentVideo())
	store.end(room)
	require.ErrorIs(t, room.changeVideo(second, 2), fiber.ErrNotFound)
}

func TestAdjacentVideosUsePathOrderAndKeepUnfinishedEpisodes(t *testing.T) {
	t.Parallel()

	series := &dto.TorrentEntity{FilePathMap: make(map[string]*dto.FileEntity)}
	add := func(path, kind string, completed bool) *dto.FileEntity {
		file := &dto.FileEntity{Path: path, Mimetype: kind, Completed: completed, Torrent: series}
		series.FilePathMap[path] = file

		return file
	}

	last := add("Season 2/01.avi", "video/x-msvideo", true)
	first := add("Season 1/10.mp4", "video/mp4", true)
	middle := add("Season 1/2.mkv", "video/x-matroska", false)
	add("Season 1/10.srt", "text/plain", true)
	add("Season 1/2.txt", "text/plain", true)

	previous, next := adjacentVideos(first)
	require.Nil(t, previous)
	require.Same(t, middle, next)
	require.Contains(t, navigationAttributes(next), "disabled")

	previous, next = adjacentVideos(middle)
	require.Same(t, first, previous)
	require.Same(t, last, next)

	previous, next = adjacentVideos(last)
	require.Same(t, middle, previous)
	require.Nil(t, next)
}
