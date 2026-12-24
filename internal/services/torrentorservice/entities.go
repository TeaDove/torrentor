package torrentorservice

import (
	"mime"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent"
	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/utils/convutils"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/utils/hashutil"
)

func (r *Service) makeTorrentMeta(torrentObj *torrent.Torrent) (*dto.TorrentEntity, error) {
	metainfo := torrentObj.Metainfo()

	magnet, err := metainfo.MagnetV2()
	if err != nil {
		return nil, errors.Wrap(err, "error getting magnet v2")
	}

	torrentMeta := dto.TorrentEntity{
		Name: torrentObj.Name(),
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

		path := torrentFile.DisplayPath()
		extension := filepath.Ext(path)
		mimeType := mime.TypeByExtension(extension)

		if strings.EqualFold(extension, ".avi") && !strings.HasPrefix(mimeType, "video/") {
			mimeType = "video/x-msvideo"
		}

		file := &dto.FileEntity{
			Name:      filepath.Base(path),
			Path:      path,
			PathHash:  hashutil.MD5Base64(path),
			Mimetype:  mimeType,
			Size:      convutils.Byte(torrentFile.Length()),
			Completed: false,
			Obj:       torrentFile,
			Torrent:   &torrentMeta,
		}

		torrentMeta.AppendFile(file)
	}

	return &torrentMeta, nil
}
