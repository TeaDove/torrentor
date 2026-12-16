package dto

import (
	"strconv"
	"strings"
)

type Metadata struct {
	Streams   []Stream          `json:"streams"`
	StreamMap map[string]Stream `json:"-"`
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
	Index         int       `json:"index"`
	CodecName     string    `json:"codec_name"`
	CodecLongName string    `json:"codec_long_name"`
	CodecType     CodecType `json:"codec_type"`
	Tags          Tag       `json:"tags,omitempty"`
}

func (r *Stream) StreamFile(suffix string) string {
	return r.String() + suffix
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
