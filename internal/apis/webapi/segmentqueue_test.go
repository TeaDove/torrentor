package webapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSegmentQueueRotatesViewers(t *testing.T) {
	t.Parallel()

	var queue segmentQueue

	first := segmentViewer{1}
	second := segmentViewer{2}
	third := segmentViewer{3}

	for range segmentSlots {
		requireClosed(t, queue.enqueue(first))
	}

	firstNext := queue.enqueue(first)
	firstLast := queue.enqueue(first)
	secondNext := queue.enqueue(second)
	thirdNext := queue.enqueue(third)

	requirePending(t, firstNext)
	queue.release()
	requireClosed(t, firstNext)
	requirePending(t, firstLast)
	queue.release()
	requireClosed(t, secondNext)
	requirePending(t, firstLast)
	queue.release()
	requireClosed(t, thirdNext)
	requirePending(t, firstLast)
	queue.release()
	requireClosed(t, firstLast)
	queue.release()
	queue.release()
	require.Zero(t, queue.active)
	require.Empty(t, queue.turns)
}

func requirePending(t *testing.T, ready <-chan struct{}) {
	t.Helper()

	select {
	case <-ready:
		t.Fatal("unexpected segment grant")
	default:
	}
}

func requireClosed(t *testing.T, ready <-chan struct{}) {
	t.Helper()

	select {
	case <-ready:
	default:
		t.Fatal("missing segment grant")
	}
}
