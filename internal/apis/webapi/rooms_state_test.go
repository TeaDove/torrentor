package webapi

import (
	"crypto/sha256"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func TestWatchRoomRetriesAndRevocation(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}
	owner := sha256.Sum256([]byte("room host"))
	video := roomVideo{pathHash: "room video"}

	room, err := store.create(owner, video, 12)
	require.NoError(t, err)

	repeated, err := store.create(owner, video, 15)
	require.NoError(t, err)
	require.Same(t, room, repeated)

	state := roomPlayback{Position: 20, Playing: true, Rate: 1, Revision: 1}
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

func TestWatchGuestCookieIsScopedToRoom(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	first, err := store.create([sha256.Size]byte{}, roomVideo{pathHash: "first"}, 0)
	require.NoError(t, err)

	second, err := store.create([sha256.Size]byte{}, roomVideo{pathHash: "second"}, 0)
	require.NoError(t, err)

	const encoded = "Vmlld2Vy"
	cookie := encoded + "." + first.signGuest(encoded)

	require.Equal(t, "Viewer", first.guestName(cookie))
	require.Empty(t, second.guestName(cookie))
	require.Empty(t, first.guestName("Vmlld2VyMg."+first.signGuest(encoded)))
}

func TestWatchRoomViewerPresence(t *testing.T) {
	t.Parallel()

	store := roomStore{rooms: make(map[string]*watchRoom)}

	room, err := store.create([sha256.Size]byte{}, roomVideo{}, 0)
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
