package webapi

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"
	"golang.org/x/time/rate"
)

const segmentChunk = 32 << 10

type segmentFiles struct {
	root string
	wait func(int) error
}

type segmentFile struct {
	fs.File
	io.Seeker
	wait func(int) error
}

func (r *Presentation) LimitHLS(ctx context.Context, root string, mbps uint16) {
	if mbps == 0 {
		return
	}

	limiter := rate.NewLimiter(rate.Limit(mbps)*125000, 4*segmentChunk)
	r.segmentStats.files = &segmentFiles{
		root: root,
		wait: func(n int) error { return limiter.WaitN(ctx, n) },
	}
}

func (s *segmentFiles) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}

	file, err := os.OpenInRoot(s.root, filepath.FromSlash(name))
	if err != nil {
		return nil, errors.Wrap(err, "open HLS asset")
	}

	return s.paced(file), nil
}

func (s *segmentFiles) paced(file *os.File) *segmentFile {
	return &segmentFile{File: file, Seeker: file, wait: s.wait}
}

func (f *segmentFile) Read(buffer []byte) (int, error) {
	n, err := f.File.Read(buffer[:min(len(buffer), segmentChunk)])
	if n > 0 {
		waitErr := f.wait(n)
		if waitErr != nil {
			return 0, errors.Wrap(waitErr, "pace HLS segment")
		}
	}

	return n, err
}

func (s *segmentStats) sendAsset(c fiber.Ctx, path string) error {
	options := fiber.SendFile{ByteRange: true}

	if s.files != nil && filepath.Ext(path) == ".m4s" {
		name, err := filepath.Rel(s.files.root, path)
		if err != nil || !filepath.IsLocal(name) {
			return fiber.ErrNotFound
		}

		path = filepath.ToSlash(name)
		options.FS = s.files
	}

	return errors.WithStack(c.SendFile(path, options))
}
