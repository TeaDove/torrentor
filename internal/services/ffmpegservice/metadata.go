package ffmpegservice

import (
	"context"
	"encoding/json"
	"os/exec"

	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

func (r *Service) ExportMetadata(ctx context.Context, filePath string) (dto.Metadata, error) {
	command := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_streams", "-of", "json", "-i", filePath)

	metadataRaw, err := command.Output()
	if err != nil {
		return dto.Metadata{}, errors.Wrap(err, "failed to fetch ffmpeg metadata")
	}

	var metadata dto.Metadata

	err = json.Unmarshal(metadataRaw, &metadata)
	if err != nil {
		return dto.Metadata{}, errors.Wrap(err, "failed to unmarshal ffmpeg metadata")
	}

	metadata.StreamMap = make(map[string]dto.Stream, len(metadata.Streams))
	for _, stream := range metadata.Streams {
		metadata.StreamMap[stream.String()] = stream
	}

	return metadata, nil
}
