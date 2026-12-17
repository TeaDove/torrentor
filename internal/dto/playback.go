package dto

import (
	"path/filepath"
	"strings"
)

type MediaTrack struct {
	ID        string `json:"id"`
	Language  string `json:"language,omitempty"`
	Title     string `json:"title,omitempty"`
	Default   bool   `json:"default,omitempty"`
	Forced    bool   `json:"forced,omitempty"`
	Available bool   `json:"available"`
	External  bool   `json:"external,omitempty"`
}

type PlaybackMedia struct {
	Audio     []MediaTrack `json:"audio"`
	Subtitles []MediaTrack `json:"subtitles"`
}

func (r *FileEntity) IsMatroskaVideo() bool {
	return r.Mimetype == MatroskaMimeType || (r.IsVideo() && strings.EqualFold(filepath.Ext(r.Name), ".mkv"))
}
