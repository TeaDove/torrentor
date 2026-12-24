package dto

import (
	"strconv"
	"strings"
)

type Metadata struct {
	AudioBytesPerSecond float64           `json:"-"`
	Duration            float64           `json:"-"`
	Streams             []Stream          `json:"streams"`
	StreamMap           map[string]Stream `json:"-"`
}

func (r *Metadata) AudioStreamsAsStrings() []string {
	v := make([]string, 0, len(r.Streams))

	for _, stream := range r.Streams {
		if stream.CodecType == CodecTypeAudio {
			v = append(v, stream.String())
		}
	}

	return v
}

type Stream struct {
	Index         int         `json:"index"`
	BitRate       string      `json:"bit_rate,omitempty"`
	CodecName     string      `json:"codec_name"`
	CodecLongName string      `json:"codec_long_name"`
	CodecType     CodecType   `json:"codec_type"`
	PixelFormat   string      `json:"pix_fmt,omitempty"`
	Disposition   Disposition `json:"disposition,omitempty"`
	Tags          Tag         `json:"tags,omitempty"`
}

func (r *Stream) String() string {
	fields := []string{strconv.Itoa(r.Index)}
	if r.Tags.Title != "" {
		fields = append(fields, r.Tags.Title)
	}

	if r.Tags.Language != "" {
		fields = append(fields, r.Tags.Language)
	}

	return strings.Join(fields, "-")
}

type CodecType string

const (
	CodecTypeAudio    = "audio"
	CodecTypeVideo    = "video"
	CodecTypeSubtitle = "subtitle"
)

type Tag struct {
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
}

type Disposition struct {
	Default     int `json:"default"`
	Forced      int `json:"forced"`
	AttachedPic int `json:"attached_pic"`
}
