package ffmpegservice

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	ffmpeg "github.com/u2takey/ffmpeg-go"
)

type Service struct{}

func NewService(_ context.Context) (*Service, error) {
	return &Service{}, nil
}

func runWithErr(ctx context.Context, stream *ffmpeg.Stream) error {
	return runFFmpeg(ctx, "", stream)
}

func runFFmpeg(ctx context.Context, directory string, stream *ffmpeg.Stream) error {
	var ffmpegErrBuf bytes.Buffer

	t0 := time.Now()
	args := stream.OverWriteOutput().GetArgs()
	command := exec.CommandContext(ctx, "ffmpeg", args...)
	command.Dir = directory
	command.Stderr = &ffmpegErrBuf

	err := command.Run()

	zerolog.Ctx(ctx).
		Debug().
		Str("elapsed", time.Since(t0).String()).
		Str("command", strings.Join(args, " ")).
		Bool("ok", err == nil).
		Msg("ffmpeg.called")

	if err != nil {
		contextErr := ctx.Err()
		if contextErr != nil {
			return errors.Wrap(contextErr, "stop ffmpeg")
		}

		if ffmpegErrBuf.Len() > 0 {
			return errors.Errorf("failed to run ffmpeg: %s", ffmpegErrBuf.String())
		}

		return errors.Wrap(err, "failed to run ffmpeg")
	}

	return nil
}
