package webapi

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/gofiber/fiber/v3"
)

const (
	roomLifetime        = 8 * time.Hour
	roomLimit           = 64
	roomConnectionLimit = 32
	roomMaxPosition     = 7 * 24 * 60 * 60
)

type roomStore struct {
	mu    sync.Mutex
	rooms map[string]*watchRoom
}

type roomVideo struct {
	hash     metainfo.Hash
	pathHash string
	title    string
}

type watchRoom struct {
	id         string
	invitation string
	memberKey  string
	owner      [sha256.Size]byte
	creator    string
	hash       metainfo.Hash
	expires    time.Time

	mu          sync.Mutex
	changed     chan struct{}
	title       string
	state       roomPlayback
	updated     time.Time
	nextJoin    time.Time
	closed      bool
	viewers     map[string]int
	connections int
}

type roomPlayback struct {
	File     string  `json:"file"`
	Position float64 `json:"position"`
	Playing  bool    `json:"playing"`
	Ended    bool    `json:"ended"`
	Rate     float64 `json:"rate"`
	Revision uint64  `json:"revision"`
}

type roomSnapshot struct {
	roomPlayback
	Viewers []string `json:"viewers"`
	DelayMs int64    `json:"delayMs,omitempty"`
}

type roomListing struct {
	ID      string `json:"id"`
	Creator string `json:"creator"`
	Title   string `json:"title"`
	Viewers int    `json:"viewers"`
}

func (s *roomStore) active() []roomListing {
	s.mu.Lock()
	defer s.mu.Unlock()

	rooms := make([]roomListing, 0, len(s.rooms))
	for _, room := range s.rooms {
		listing, active := room.listing()
		if active {
			rooms = append(rooms, listing)
		}
	}

	slices.SortFunc(rooms, func(first, second roomListing) int {
		return cmp.Or(cmp.Compare(first.Creator, second.Creator), cmp.Compare(first.ID, second.ID))
	})

	return rooms
}

func (r *watchRoom) listing() (roomListing, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	active := r.connections > 0 && !r.closed && time.Now().Before(r.expires)

	return roomListing{ID: r.id, Creator: r.creator, Title: r.title, Viewers: len(r.viewers)}, active
}

func (s *roomStore) create(
	owner [sha256.Size]byte, creator string, video roomVideo, position float64,
) (*watchRoom, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()

	for id, room := range s.rooms {
		if !room.expires.After(now) {
			delete(s.rooms, id)
			continue
		}

		if room.owner == owner && room.currentVideo() == video {
			return room, nil
		}
	}

	if len(s.rooms) >= roomLimit {
		return nil, fiber.NewError(fiber.StatusServiceUnavailable, "too many watch rooms")
	}

	room := &watchRoom{
		id:         rand.Text(),
		invitation: rand.Text(),
		memberKey:  rand.Text(),
		owner:      owner,
		creator:    creator,
		hash:       video.hash,
		title:      video.title,
		expires:    now.Add(roomLifetime),
		changed:    make(chan struct{}),
		state:      roomPlayback{File: video.pathHash, Position: position, Rate: 1},
		updated:    now,
		viewers:    make(map[string]int),
	}
	s.rooms[room.id] = room

	return room, nil
}

func (s *roomStore) get(id string) *watchRoom {
	s.mu.Lock()
	defer s.mu.Unlock()

	room := s.rooms[id]
	if room == nil || !room.expires.After(time.Now()) {
		return nil
	}

	return room
}

func (s *roomStore) end(room *watchRoom) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.rooms, room.id)
	room.close()
}

func (s *roomStore) endMatching(matches func(*watchRoom) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id, room := range s.rooms {
		if matches(room) {
			delete(s.rooms, id)
			room.close()
		}
	}
}

func (r *watchRoom) close() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.closed {
		r.closed = true
		r.notify()
	}
}

func (r *watchRoom) notify() {
	close(r.changed)
	r.changed = make(chan struct{})
}

func (r *watchRoom) snapshot() (roomSnapshot, <-chan struct{}, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state := r.state
	now := time.Now()
	state.Position = r.positionAt(now)

	viewers := make([]string, 0, len(r.viewers))
	for name := range r.viewers {
		viewers = append(viewers, name)
	}

	slices.Sort(viewers)

	return roomSnapshot{roomPlayback: state, Viewers: viewers}, r.changed, !r.closed && now.Before(r.expires)
}

func (r *watchRoom) currentVideo() roomVideo {
	r.mu.Lock()
	defer r.mu.Unlock()

	return roomVideo{hash: r.hash, pathHash: r.state.File, title: r.title}
}

func (r *watchRoom) changeVideo(target roomVideo, revision uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	if r.closed || !now.Before(r.expires) {
		return fiber.ErrNotFound
	}

	if target.hash != r.hash || target.pathHash == "" {
		return fiber.ErrBadRequest
	}

	if target.pathHash == r.state.File {
		return nil
	}

	if revision != r.state.Revision {
		return fiber.ErrConflict
	}

	r.title = target.title
	r.state = roomPlayback{File: target.pathHash, Rate: 1, Revision: revision + 1}
	r.updated = now
	r.nextJoin = now
	r.notify()

	return nil
}

func (r *watchRoom) positionAt(now time.Time) float64 {
	if !r.state.Playing {
		return r.state.Position
	}

	return r.state.Position + now.Sub(r.updated).Seconds()*r.state.Rate
}

func (r *watchRoom) update(next roomPlayback) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed || !time.Now().Before(r.expires) {
		return fiber.ErrNotFound
	}

	if next.Revision <= r.state.Revision {
		return nil
	}

	if next.File != r.state.File || next.Revision != r.state.Revision+1 || (next.Playing && r.connections == 0) {
		return fiber.ErrConflict
	}

	r.state = next
	r.updated = time.Now()
	r.notify()

	return nil
}

func (r *watchRoom) connect(viewer string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed || viewer == "" || r.connections >= roomConnectionLimit || !time.Now().Before(r.expires) {
		return false
	}

	r.connections++
	r.viewers[viewer]++
	r.notify()

	return true
}

func (r *watchRoom) disconnect(viewer string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.connections--

	if r.connections == 0 && !r.closed {
		now := time.Now()
		r.state.Position = r.positionAt(now)
		r.state.Playing = false
		r.state.Revision++
		r.updated = now
	}

	r.viewers[viewer]--
	if r.viewers[viewer] == 0 {
		delete(r.viewers, viewer)
	}

	r.notify()
}

func validRoomPosition(position float64) bool {
	return !math.IsNaN(position) && position >= 0 && position <= roomMaxPosition
}

func (r *watchRoom) reserveJoin(now time.Time) time.Duration {
	const (
		spacing = 1200 * time.Millisecond
		maxWait = 6 * spacing
	)

	r.mu.Lock()
	defer r.mu.Unlock()

	delay := min(max(r.nextJoin.Sub(now), 0), maxWait)
	r.nextJoin = now.Add(delay + spacing)

	return delay
}
