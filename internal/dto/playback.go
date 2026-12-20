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
	PrepareMillis int64        `json:"prepareMillis,omitempty"`
	Prewarm       bool         `json:"prewarm,omitempty"`
	Audio         []MediaTrack `json:"audio"`
	Subtitles     []MediaTrack `json:"subtitles"`
}

func (r *FileEntity) PlaybackFormat() string {
	if r.Mimetype == MatroskaMimeType {
		return "matroska"
	}

	if !r.IsVideo() {
		return ""
	}

	switch strings.ToLower(filepath.Ext(r.Name)) {
	case ".mkv":
		return "matroska"
	case ".avi":
		return "avi"
	default:
		return ""
	}
}
