package ffmpegservice

import (
	"context"
	"maps"
	"path/filepath"
	"strings"

	"github.com/cockroachdb/errors"
	ffmpeg "github.com/u2takey/ffmpeg-go"

	"github.com/teadove/torrentor/internal/dto"
)

func (*Service) PrepareReduced(
	ctx context.Context, original, directory string, percent int, report ProgressReporter,
) error {
	info, err := readMediaPlaylist(original, videoPlaylist)
	if err != nil {
		return errors.Wrap(err, "read original video timeline")
	}

	bitrate := max(1_000, int64(float64(info.bytes)*8/info.duration)*int64(percent)/100)
	peak := bitrate * 6 / 5
	options := hlsOptions("init-video.mp4", "segment-video-%06d.m4s", "0.01")
	maps.Copy(options, ffmpeg.KwArgs{
		streamMapOption: "0:v:0", "c:v": "libx264", "preset": "veryfast", "pix_fmt": playbackPixelFormat, "threads:v": 2,
		"b:v": bitrate, "maxrate": peak, "bufsize": peak,
		"g": 999_999, "sc_threshold": 0, "force_key_frames": strings.Join(info.keyframes, ","),
	})

	stream := playbackInput(filepath.Join(original, videoPlaylist), hlsFormat).
		Output(videoPlaylist, options).GlobalArgs("-nostdin", "-v", "error")

	return runFFmpegProgress(ctx, directory, stream, stageProgress(report, info.duration, 0, 1))
}

func (*Service) PrepareMono(
	ctx context.Context, source, directory, format string,
	tracks []dto.MediaTrack, duration float64, report ProgressReporter,
) error {
	for index, track := range tracks {
		stem := "audio-" + track.ID
		options := hlsOptions("init-"+stem+".mp4", "segment-"+stem+"-%06d.m4s", "4")
		maps.Copy(options, ffmpeg.KwArgs{
			streamMapOption: "0:" + track.ID, "c:a": "aac", "profile:a": "aac_low", "ac": 1, "b:a": "64k",
		})

		stream := playbackInput(source, format).
			Output(stem+".m3u8", options).GlobalArgs("-nostdin", "-v", "error")

		err := runFFmpegProgress(ctx, directory, stream, stageProgress(report, duration, index, len(tracks)))
		if err != nil {
			return errors.Wrap(err, "prepare mono audio track")
		}
	}

	return nil
}
