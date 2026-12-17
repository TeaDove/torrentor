package torrentorservice

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
)

var (
	ErrArchiveIncomplete = errors.New("torrent download is not complete")
	ErrArchiveInUse      = errors.New("torrent is being downloaded as a ZIP")
)

type archiveEntry struct {
	name string
	path string
	size int64
}

func (r *Service) OpenTorrentArchive(ctx context.Context, hash metainfo.Hash) (string, io.ReadCloser, error) {
	torrent, release, err := r.reserveTorrentArchive(ctx, hash)
	if err != nil {
		return "", nil, errors.Wrap(err, "reserve torrent for archive")
	}

	root, err := os.OpenRoot(torrent.RootLocation())
	if err != nil {
		release()

		return "", nil, errors.Wrap(err, "open torrent directory")
	}

	entries, err := prepareArchive(root, torrent)
	if err != nil {
		release()

		return "", nil, errors.Wrap(errors.Join(err, root.Close()), "prepare torrent archive")
	}

	reader, writer := io.Pipe()
	stop := context.AfterFunc(r.monitorContext, func() { _ = reader.CloseWithError(context.Canceled) })

	go func() {
		defer stop()

		writeErr := errors.Join(writeArchive(writer, root, entries), root.Close())
		if writeErr != nil && !errors.IsAny(writeErr, io.ErrClosedPipe, context.Canceled) {
			zerolog.Ctx(ctx).Error().Err(writeErr).Msg("stream torrent archive")
		}

		release()

		_ = writer.CloseWithError(writeErr)
	}()

	return torrent.Name, reader, nil
}

func (r *Service) reserveTorrentArchive(
	ctx context.Context,
	hash metainfo.Hash,
) (*dto.TorrentEntity, func(), error) {
	release, err := r.beginTorrentOperation(ctx, hash)
	if err != nil {
		return nil, nil, errors.Wrap(err, "start torrent archive")
	}

	defer release()

	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	download, ok := r.hashToTorrent[hash]
	if !ok || download.removing {
		return nil, nil, ErrDownloadNotFound
	}

	if !download.entity.Completed {
		return nil, nil, ErrArchiveIncomplete
	}

	download.archives++

	r.pendingOps.Add(1)

	return snapshotTorrent(download.entity), func() {
		r.hashToTorrentMu.Lock()
		download.archives--
		r.hashToTorrentMu.Unlock()
		r.pendingOps.Done()
	}, nil
}

func prepareArchive(root *os.Root, torrent *dto.TorrentEntity) ([]archiveEntry, error) {
	directory, err := filepath.Rel(torrent.RootLocation(), torrent.RawLocation())
	if err != nil {
		return nil, errors.Wrap(err, "resolve torrent archive directory")
	}

	if !filepath.IsLocal(directory) {
		return nil, errors.New("invalid archive directory")
	}

	files := torrent.FlatFiles()
	entries := make([]archiveEntry, 0, len(files))

	for _, file := range files {
		name := file.Path
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") || (len(name) >= 2 && name[1] == ':') {
			return nil, errors.New("invalid archive entry path")
		}

		path := filepath.Join(directory, name)
		size := file.Obj.Length()

		if size != 0 {
			info, err := root.Stat(path)
			if err != nil {
				return nil, errors.Wrap(err, "stat archive entry")
			}

			if !info.Mode().IsRegular() || info.Size() != size {
				return nil, errors.New("torrent file does not match the archive entry")
			}
		}

		entries = append(entries, archiveEntry{name: name, path: path, size: size})
	}

	return entries, nil
}

func writeArchive(destination io.Writer, root *os.Root, entries []archiveEntry) error {
	archive := zip.NewWriter(destination)

	for _, entry := range entries {
		file, err := archive.CreateHeader(&zip.FileHeader{Name: entry.name, Method: zip.Store})
		if err != nil {
			return errors.Wrap(err, "create archive entry")
		}

		if entry.size > 0 {
			err = copyArchiveEntry(file, root, entry)
			if err != nil {
				return errors.Wrap(err, "write archive entry")
			}
		}
	}

	err := archive.Close()
	if err != nil {
		return errors.Wrap(err, "finish torrent archive")
	}

	return nil
}

func copyArchiveEntry(destination io.Writer, root *os.Root, entry archiveEntry) error {
	file, err := root.Open(entry.path)
	if err != nil {
		return errors.Wrap(err, "open archive entry")
	}

	_, copyErr := io.CopyN(destination, file, entry.size)

	err = errors.Join(copyErr, file.Close())
	if err != nil {
		return errors.Wrap(err, "copy archive entry")
	}

	return nil
}
