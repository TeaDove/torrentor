package ffmpegservice

import (
	"context"
	"encoding/json"

	"github.com/cockroachdb/errors"
	ffmpeg "github.com/u2takey/ffmpeg-go"

	"github.com/teadove/torrentor/internal/dto"
)

func (r *Service) ExportMetadata(_ context.Context, filePath string) (dto.Metadata, error) {
	metadataRaw, err := ffmpeg.Probe(filePath)
	if err != nil {
		return dto.Metadata{}, errors.Wrap(err, "failed to fetch ffmpeg metadata")
	}

	var metadata dto.Metadata

	err = json.Unmarshal([]byte(metadataRaw), &metadata)
	if err != nil {
		return dto.Metadata{}, errors.Wrap(err, "failed to unmarshal ffmpeg metadata")
	}

	metadata.StreamMap = make(map[string]dto.Stream, len(metadata.Streams))
	for _, stream := range metadata.Streams {
		metadata.StreamMap[stream.String()] = stream
	}

	return metadata, nil
}
