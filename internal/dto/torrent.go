package dto

import (
	"path"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"
	"github.com/teadove/teasutils/utils/redactutils"
)

type TorrentEntity struct {
	CreatedAt time.Time `json:"createdAt"`
	Name      string    `json:"name"`

	FilePathMap map[string]*FileEntity `json:"filePathMap,omitempty"`
	FileHashMap map[string]*FileEntity `json:"-"`

	Size                convutils.Byte `json:"size"`
	PreparedSize        convutils.Byte `json:"preparedSize"`
	PreparedSizePending bool           `json:"preparedSizePending,omitempty"`
	Preparation         PrepareStats   `json:"preparation"`
	Prepare             PrepareOptions `json:"prepare"`

	InfoHash       metainfo.Hash    `json:"infoHash"`
	Completed      bool             `json:"completed"`
	Paused         bool             `json:"paused"`
	SeedingPaused  bool             `json:"seedingPaused"`
	UploadPaused   bool             `json:"uploadPaused"`
	DownloadPaused bool             `json:"downloadPaused"`
	Progress       DownloadProgress `json:"progress"`

	Meta Meta `json:"meta,omitempty"`

	TorrentDataDir string           `json:"-"`
	UnpackDataDir  string           `json:"-"`
	Obj            *torrent.Torrent `json:"-"`
}

type Meta struct {
	Pieces      uint64 `json:"pieces"`
	PieceLength uint64 `json:"piecesLength"`
	Magnet      string `json:"magnet"`
}

func (r *TorrentEntity) AppendFile(file *FileEntity) {
	r.Size += file.Size

	r.FilePathMap[file.Path] = file
	r.FileHashMap[file.PathHash] = file
}

func (r *TorrentEntity) RootLocation() string {
	return path.Join(r.TorrentDataDir, r.InfoHash.String())
}

func (r *TorrentEntity) RawLocation() string {
	if r.Obj != nil && (r.Name == metainfo.NoName || !r.Obj.Info().IsDir()) {
		return r.RootLocation()
	}

	return path.Join(r.RootLocation(), r.Name)
}

func (r *TorrentEntity) UnpackLocation() string {
	return path.Join(r.UnpackDataDir, r.InfoHash.String())
}

func (r *TorrentEntity) MarshalZerologObject(e *zerolog.Event) {
	e.
		Str("infohash", redactutils.Trim(r.InfoHash.String())).
		Str("name", r.Name).
		Str("size", r.Size.String())
}
