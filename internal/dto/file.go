package dto

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anacrolix/torrent"
	"github.com/rs/zerolog"
	"github.com/teadove/teasutils/utils/convutils"
	"github.com/teadove/teasutils/utils/redactutils"
)

type FileEntity struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	PathHash string `json:"pathHash"`

	Mimetype     string         `json:"mimetype,omitempty"`
	Size         convutils.Byte `json:"size"`
	PreparedSize convutils.Byte `json:"preparedSize"`

	Completed bool             `json:"completed"`
	Progress  DownloadProgress `json:"progress"`
	Priority  bool             `json:"priority"`
	Queued    bool             `json:"queued"`

	PrepareSubtitle   int    `json:"prepareSubtitle,omitempty"`
	PrepareSubtitles  int    `json:"prepareSubtitles,omitempty"`
	PreparePercent    *int   `json:"preparePercent,omitempty"`
	PrepareETASeconds *int64 `json:"prepareETASeconds,omitempty"`
	Preparation       string `json:"preparation,omitempty"`

	Meta    Metadata       `json:"meta,omitempty"`
	Obj     *torrent.File  `json:"-"`
	Torrent *TorrentEntity `json:"-"`
}

func (r *FileEntity) MarshalZerologObject(e *zerolog.Event) {
	e.Str("hash", redactutils.Trim(r.PathHash)).Str("name", r.Name).Str("size", r.Size.String())
}

func (r *FileEntity) BaseName() string {
	return filepath.Base(r.Name)
}

func (r *FileEntity) NameWithoutExt() string {
	return strings.TrimSuffix(r.BaseName(), filepath.Ext(r.Name))
}

func (r *FileEntity) IsVideo() bool {
	return strings.Split(r.Mimetype, "/")[0] == "video"
}

func (r *FileEntity) Location() string {
	return path.Join(r.Torrent.RawLocation(), r.Path)
}

func (r *FileEntity) LocationInUnpack() string {
	return path.Join(r.Torrent.UnpackLocation(), r.PathHash)
}

type FileWithContent struct {
	*FileEntity
	OSFile *os.File `json:"-"`
}

func fileCompare(first, second *FileEntity) int {
	return strings.Compare(first.Path, second.Path)
}

func (r *TorrentEntity) FlatFiles() []*FileEntity {
	return slices.SortedFunc(maps.Values(r.FilePathMap), fileCompare)
}
