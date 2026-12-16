package torrentorservice

import (
	"context"
	"mime"
	"path/filepath"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/utils/convutils"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/utils/hashutil"
)

func (r *Service) makeTorrentMeta(ctx context.Context, torrentObj *torrent.Torrent) (*dto.TorrentEntity, error) {
	createdAt := time.Now().UTC()

	metainfo := torrentObj.Metainfo()

	magnet, err := metainfo.MagnetV2()
	if err != nil {
		return nil, errors.Wrap(err, "error getting magnet v2")
	}

	torrentMeta := dto.TorrentEntity{
		CreatedAt: createdAt,
		Name:      torrentObj.Name(),
		Meta: dto.Meta{
			Pieces:      uint64(torrentObj.NumPieces()),
			PieceLength: uint64(torrentObj.Info().PieceLength),
			Magnet:      magnet.String(),
		},
		InfoHash:       torrentObj.InfoHash(),
		TorrentDataDir: r.torrentDataDir,
		UnpackDataDir:  r.unpackDataDir,
		Obj:            torrentObj,
	}

	torrentMeta.FilePathMap = make(map[string]*dto.FileEntity, len(torrentObj.Files()))
	torrentMeta.FileHashMap = make(map[string]*dto.FileEntity, len(torrentObj.Files()))

	for _, torrentFile := range torrentObj.Files() {
		if torrentFile == nil {
			continue
		}

		path := dto.TrimFirstDir(torrentFile.Path())
		file := &dto.FileEntity{
			Name:      filepath.Base(torrentFile.Path()),
			Path:      path,
			PathHash:  hashutil.MD5Base64(path),
			Mimetype:  mime.TypeByExtension(filepath.Ext(torrentFile.Path())),
			Size:      convutils.Byte(torrentFile.Length()),
			Completed: false,
			Obj:       torrentFile,
			Torrent:   &torrentMeta,
		}

		file.Meta, _ = r.ffmpegService.ExportMetadata(ctx, file.Location())
		torrentMeta.AppendFile(file)
	}

	return &torrentMeta, nil
}
