package webapi

import (
	"context"
	"crypto/sha256"
	"slices"
	"sync"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/contrib/v3/websocket"
)

const segmentSlots = 2

type segmentViewer = [sha256.Size]byte

type segmentTurns struct {
	viewer  segmentViewer
	waiting []chan struct{}
}

type segmentQueue struct {
	mu     sync.Mutex
	active int
	turns  []segmentTurns
}

func (q *segmentQueue) enqueue(viewer segmentViewer) <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()

	ready := make(chan struct{})
	index := slices.IndexFunc(q.turns, func(turn segmentTurns) bool { return turn.viewer == viewer })

	if index == -1 {
		q.turns = append(q.turns, segmentTurns{viewer: viewer, waiting: []chan struct{}{ready}})
	} else {
		q.turns[index].waiting = append(q.turns[index].waiting, ready)
	}

	q.dispatch()

	return ready
}

func (q *segmentQueue) release() {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.active--
	q.dispatch()
}

func (q *segmentQueue) dispatch() {
	for q.active < segmentSlots && len(q.turns) > 0 {
		turn := q.turns[0]
		q.turns = slices.Delete(q.turns, 0, 1)
		q.active++

		close(turn.waiting[0])

		if len(turn.waiting) > 1 {
			turn.waiting = turn.waiting[1:]
			q.turns = append(q.turns, turn)
		}
	}
}

func (r *Presentation) sendFairSegment(
	ctx context.Context, conn *websocket.Conn, viewer segmentViewer, path string,
) error {
	<-r.segmentQueue.enqueue(viewer)

	release := sync.OnceFunc(r.segmentQueue.release)
	defer release()

	timer := time.AfterFunc(time.Second, release)
	defer timer.Stop()

	if ctx.Err() != nil {
		return errors.Wrap(ctx.Err(), "stop segment")
	}

	err := r.segmentStats.writeVideoSegment(conn, path, true)
	if err != nil {
		return errors.WithStack(err)
	}

	err = conn.SetReadDeadline(time.Now().Add(time.Minute))
	if err != nil {
		return errors.Wrap(err, "set receipt deadline")
	}

	kind, data, err := conn.ReadMessage()
	if err != nil {
		return errors.Wrap(err, "receive segment receipt")
	}

	if kind != websocket.TextMessage || string(data) != "received" {
		return errors.New("invalid segment receipt")
	}

	return nil
}

func (r *Presentation) segmentSender(
	ctx context.Context, viewer segmentViewer, chunked, fair bool,
) func(*websocket.Conn, string) error {
	return func(conn *websocket.Conn, path string) error {
		if fair {
			return r.sendFairSegment(ctx, conn, viewer, path)
		}

		return r.segmentStats.writeVideoSegment(conn, path, chunked)
	}
}
