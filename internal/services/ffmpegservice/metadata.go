package ffmpegservice

import (
	"context"
	"encoding/json"
	"math"
	"os/exec"
	"strconv"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"

	"github.com/teadove/torrentor/internal/dto"
)

func (r *Service) ExportMetadata(ctx context.Context, filePath string) (dto.Metadata, error) {
	command := exec.CommandContext(ctx, "ffprobe", "-v", "error",
		"-show_streams", "-show_format", "-of", "json", "-i", filePath)

	metadataRaw, err := command.Output()
	if err != nil {
		return dto.Metadata{}, errors.Wrap(err, "failed to fetch ffmpeg metadata")
	}

	var report struct {
		dto.Metadata
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}

	err = json.Unmarshal(metadataRaw, &report)
	if err != nil {
		return dto.Metadata{}, errors.Wrap(err, "failed to unmarshal ffmpeg metadata")
	}

	metadata := report.Metadata
	metadata.Duration = probeDuration(ctx, report.Format.Duration)

	metadata.StreamMap = make(map[string]dto.Stream, len(metadata.Streams))
	for _, stream := range metadata.Streams {
		metadata.StreamMap[stream.String()] = stream
	}

	return metadata, nil
}

func probeDuration(ctx context.Context, value string) float64 {
	if value == "" || value == "N/A" {
		return 0
	}

	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("ffprobe.duration.invalid")

		return 0
	}

	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0
	}

	return seconds
}
