package webapi

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"
)

type tvSegment struct {
	done    chan struct{}
	content []byte
	err     error
}

type tvCache struct {
	mu      sync.Mutex
	entries map[string]*tvSegment
	slots   chan struct{}
	used    int
}

func newTVCache() *tvCache {
	return &tvCache{entries: make(map[string]*tvSegment), slots: make(chan struct{}, 2)}
}

func (s *tvCache) load(ctx context.Context, key string, build func(context.Context) ([]byte, error)) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	s.mu.Lock()

	entry := s.entries[key]
	if entry != nil {
		s.mu.Unlock()

		select {
		case <-entry.done:
			return entry.content, entry.err
		case <-ctx.Done():
			return nil, errors.Wrap(ctx.Err(), "wait for TV segment")
		}
	}

	entry = &tvSegment{done: make(chan struct{})}
	s.entries[key] = entry
	s.mu.Unlock()

	select {
	case s.slots <- struct{}{}:
		entry.content, entry.err = build(ctx)

		<-s.slots
	case <-ctx.Done():
		entry.err = errors.Wrap(ctx.Err(), "queue TV segment")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	close(entry.done)

	size := cap(entry.content)
	if entry.err != nil || s.used+size > 32<<20 {
		delete(s.entries, key)
		return entry.content, entry.err
	}

	s.used += size

	time.AfterFunc(30*time.Second, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.entries, key)
		s.used -= size
	})

	return entry.content, nil
}

const tvOriginal = "original"

func tvProfile(value string) string {
	if value == tvOriginal {
		return ""
	}

	return value
}

func (r *Presentation) tvAsset(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	track := c.Params("track")
	if track == "none" {
		track = ""
	}

	asset := c.Params("asset")
	index, err := strconv.Atoi(strings.TrimSuffix(asset, ".ts"))

	if asset != "index.m3u8" && (err != nil || index < 0 || asset != strconv.Itoa(index)+".ts") {
		return fiber.ErrNotFound
	}

	stream, err := r.torrentorService.TVStream(
		file,
		tvProfile(c.Params("quality")),
		tvProfile(c.Params("sound")),
		track,
	)
	if err != nil {
		return playbackError(err)
	}

	if asset == "index.m3u8" {
		c.Set(fiber.HeaderContentType, "application/vnd.apple.mpegurl")

		return c.Send(stream.Playlist())
	}

	if !stream.HasSegment(index) {
		return fiber.ErrNotFound
	}

	content, err := r.tvSegments.load(c.Context(), c.Path(), func(ctx context.Context) ([]byte, error) {
		return stream.Segment(ctx, index)
	})
	if err != nil {
		r.segmentStats.failures.Add(1)

		return errors.Wrap(err, "serve TV segment")
	}

	return r.segmentStats.sendTS(c, content)
}

type tvReader struct {
	reader *bytes.Reader
	files  *segmentFiles
}

func (r *tvReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer[:min(len(buffer), segmentChunk)])
	if r.files != nil && n > 0 {
		waitErr := r.files.wait(n)
		if waitErr != nil {
			return 0, errors.Wrap(waitErr, "pace TV segment")
		}
	}

	return n, err
}

func (s *segmentStats) sendTS(c fiber.Ctx, content []byte) error {
	c.Set(fiber.HeaderContentType, "video/mp2t")
	c.Set(fiber.HeaderAcceptRanges, "bytes")

	if c.Get(fiber.HeaderRange) != "" {
		size := len(content)
		request, err := c.Range(int64(size))

		if err != nil || request.Type != "bytes" || len(request.Ranges) != 1 {
			c.Set(fiber.HeaderContentRange, fmt.Sprintf("bytes */%d", size))

			return c.SendStatus(fiber.StatusRequestedRangeNotSatisfiable)
		}

		part := request.Ranges[0]

		c.Status(fiber.StatusPartialContent)
		c.Set(fiber.HeaderContentRange, fmt.Sprintf("bytes %d-%d/%d", part.Start, part.End, size))
		content = content[part.Start : part.End+1]
	}

	s.requests.Add(1)
	s.bytes.Add(int64(len(content)))

	return c.SendStream(&tvReader{reader: bytes.NewReader(content), files: s.files}, len(content))
}
