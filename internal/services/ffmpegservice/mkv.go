package ffmpegservice

import (
	"context"
	"fmt"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	ffmpeg "github.com/u2takey/ffmpeg-go"
)

func (r *Service) MKVExportMP4(ctx context.Context, filePath string, audioIdx int, distPath string) error {
	err := runWithErr(ctx, ffmpeg.
		Input(filePath).
		Output(distPath,
			ffmpeg.KwArgs{"codec": "copy"},
			ffmpeg.KwArgs{streamMapOption: []string{"0:v:0", fmt.Sprintf("0:a:%d", audioIdx)}},
		))
	if err != nil {
		return errors.Wrap(err, "failed to run ffmpeg")
	}

	zerolog.Ctx(ctx).
		Info().
		Str("distPath", distPath).
		Msg("mp4.exported")

	return nil
}
