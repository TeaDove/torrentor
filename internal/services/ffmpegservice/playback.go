package ffmpegservice

import (
	"context"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
	ffmpeg "github.com/u2takey/ffmpeg-go"
	"golang.org/x/text/language"

	"github.com/teadove/torrentor/internal/dto"
)

const (
	videoPlaylist       = "video.m3u8"
	streamMapOption     = "map"
	hlsFormat           = "hls"
	initSegmentOption   = "hls_fmp4_init_filename"
	playbackPixelFormat = "yuv420p"
)

func (r *Service) PreparePlayback(
	ctx context.Context, source, directory, format string, report ProgressReporter,
) (dto.PlaybackMedia, error) {
	metadata, err := r.ExportMetadata(ctx, source)
	if err != nil {
		return dto.PlaybackMedia{}, errors.Wrap(err, "probe playback source")
	}

	video, audio, subtitles := playbackStreams(metadata.Streams)
	if video == nil {
		return dto.PlaybackMedia{}, errors.New("video stream not found")
	}

	progress := playbackProgress{report: report, duration: metadata.Duration}

	for _, stream := range subtitles {
		if subtitleSupported(stream.CodecName) {
			progress.subtitles++
		}
	}

	err = r.segmentPlayback(ctx, source, directory, format, *video, audio, progress.stage(0))
	if err != nil {
		return dto.PlaybackMedia{}, errors.Wrap(err, "segment playback streams")
	}

	tracks := make([]dto.MediaTrack, 0, len(audio))
	hasDefault := slices.ContainsFunc(audio, func(stream dto.Stream) bool { return stream.Disposition.Default != 0 })

	for index, stream := range audio {
		track := describeTrack(stream)
		track.Default = stream.Disposition.Default != 0 || (index == 0 && !hasDefault)
		tracks = append(tracks, track)
	}

	err = writeMasterPlaylist(directory, tracks)
	if err != nil {
		return dto.PlaybackMedia{}, errors.Wrap(err, "create playback master")
	}

	return dto.PlaybackMedia{
		Audio:     tracks,
		Subtitles: r.exportPlaybackSubtitles(ctx, source, directory, format, subtitles, progress),
	}, nil
}

func playbackStreams(streams []dto.Stream) (*dto.Stream, []dto.Stream, []dto.Stream) {
	var video *dto.Stream

	audio := make([]dto.Stream, 0)
	subtitles := make([]dto.Stream, 0)

	for _, stream := range streams {
		switch stream.CodecType {
		case dto.CodecTypeVideo:
			if stream.Disposition.AttachedPic == 0 &&
				(video == nil || stream.Disposition.Default > video.Disposition.Default) {
				video = new(stream)
			}
		case dto.CodecTypeAudio:
			audio = append(audio, stream)
		case dto.CodecTypeSubtitle:
			subtitles = append(subtitles, stream)
		}
	}

	return video, audio, subtitles
}

func (*Service) segmentPlayback(
	ctx context.Context,
	source, directory, format string,
	video dto.Stream,
	audio []dto.Stream, report func(float64, float64),
) error {
	mapping := []string{inputStreamID(video)}
	variants := make([]string, 0, len(audio)+1)

	for index, stream := range audio {
		mapping = append(mapping, inputStreamID(stream))
		variants = append(variants, fmt.Sprintf("a:%d,agroup:sound,name:audio-%d", index, stream.Index))
	}

	videoVariant := "v:0,name:video"
	options := hlsOptions("init-%v.mp4", "segment-%v-%06d.m4s", "4")
	options[streamMapOption] = mapping

	if len(audio) > 0 {
		videoVariant += ",agroup:sound"

		maps.Copy(options, ffmpeg.KwArgs{"c:a": "aac", "profile:a": "aac_low", "ac": 2, "b:a": "160k"})
	} else {
		options[initSegmentOption] = "init-video.mp4"
	}

	variants = append(variants, videoVariant)
	options["var_stream_map"] = strings.Join(variants, " ")

	if video.CodecName == "h264" && video.PixelFormat == playbackPixelFormat {
		options["c:v"] = "copy"
	} else {
		maps.Copy(options, ffmpeg.KwArgs{
			"c:v": "libx264", "pix_fmt": playbackPixelFormat, "preset": "veryfast", "crf": 22, "threads:v": 2,
			"vf": "pad=ceil(iw/2)*2:ceil(ih/2)*2", "force_key_frames": "expr:gte(t,n_forced*4)",
		})
	}

	stream := playbackInput(source, format).Output("%v.m3u8", options).
		GlobalArgs("-nostdin", "-v", "error", "-filter_threads", "2")

	return runFFmpegProgress(ctx, directory, stream, report)
}

func (r *Service) exportPlaybackSubtitles(
	ctx context.Context,
	source, directory, format string,
	streams []dto.Stream, progress playbackProgress,
) []dto.MediaTrack {
	stage := 0
	tracks := make([]dto.MediaTrack, 0, len(streams))

	for _, stream := range streams {
		track := describeTrack(stream)
		if track.Available {
			output := playbackInput(source, format).Output(
				"subtitle-"+track.ID+".vtt",
				ffmpeg.KwArgs{streamMapOption: inputStreamID(stream), "c:s": "webvtt"},
			).GlobalArgs("-nostdin", "-v", "error")

			stage++
			update := progress.stage(stage)

			err := runFFmpegProgress(ctx, directory, output, update)
			if err != nil {
				zerolog.Ctx(ctx).Warn().Err(err).Int("stream", stream.Index).Msg("playback.subtitle.failed")

				track.Available = false
			}

			if update != nil {
				update(progress.duration, 0)
			}
		}

		tracks = append(tracks, track)
	}

	return tracks
}

func subtitleSupported(codec string) bool {
	switch codec {
	case "ass", "ssa", "subrip", "webvtt", "mov_text", "text":
		return true
	default:
		return false
	}
}

func describeTrack(stream dto.Stream) dto.MediaTrack {
	lang := language.Make(stream.Tags.Language).String()
	if lang == "und" {
		lang = ""
	}

	return dto.MediaTrack{
		ID:        strconv.Itoa(stream.Index),
		Language:  lang,
		Title:     stream.Tags.Title,
		Default:   stream.Disposition.Default != 0,
		Forced:    stream.Disposition.Forced != 0,
		Available: stream.CodecType != dto.CodecTypeSubtitle || subtitleSupported(stream.CodecName),
	}
}

func inputStreamID(stream dto.Stream) string {
	return "0:" + strconv.Itoa(stream.Index)
}

func hlsOptions(initFilename, segmentFilename, duration string) ffmpeg.KwArgs {
	return ffmpeg.KwArgs{
		"f": hlsFormat, "hls_time": duration, "hls_playlist_type": "vod", "hls_segment_type": "fmp4",
		initSegmentOption: initFilename, "hls_segment_filename": segmentFilename,
	}
}

func playbackInput(source, format string) *ffmpeg.Stream {
	options := ffmpeg.KwArgs{"protocol_whitelist": "file,pipe"}
	if format != "" {
		options["f"] = format
	}

	return ffmpeg.Input(source, options)
}

func (*Service) ConvertSidecar(ctx context.Context, source, format string) ([]byte, error) {
	command := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error",
		"-protocol_whitelist", "file,pipe", "-f", format, "-i", source,
		"-map", "0:s:0", "-c:s", "webvtt", "-f", "webvtt", "pipe:1")

	content, err := command.Output()
	if err != nil {
		return nil, errors.Wrap(err, "convert subtitle sidecar")
	}

	return content, nil
}
