package ffmpegservice

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/rs/zerolog"
)

type EncodeProgress struct {
	Stage     int
	Subtitles int
	Processed float64
	Total     float64
	Speed     float64
}

type ProgressReporter func(EncodeProgress)

func stageProgress(
	report ProgressReporter, duration float64, stage, stages int,
) func(float64, float64) {
	if report == nil || duration <= 0 {
		return nil
	}

	return func(processed, speed float64) {
		report(EncodeProgress{
			Stage:     stage,
			Processed: duration*float64(stage) + min(processed, duration),
			Total:     duration * float64(stages),
			Speed:     speed,
		})
	}
}

type playbackProgress struct {
	report    ProgressReporter
	duration  float64
	subtitles int
}

func (r playbackProgress) stage(index int) func(float64, float64) {
	if r.report == nil {
		return nil
	}

	current := EncodeProgress{Stage: index, Subtitles: r.subtitles}
	if r.duration <= 0 {
		r.report(current)

		return nil
	}

	update := stageProgress(func(progress EncodeProgress) {
		progress.Subtitles = r.subtitles
		r.report(progress)
	}, r.duration, index, 1+r.subtitles)

	update(0, 0)

	return update
}

type progressOutput struct {
	ctx       context.Context
	report    func(float64, float64)
	partial   string
	processed float64
	speed     float64
}

func (r *progressOutput) Write(content []byte) (int, error) {
	data := r.partial + string(content)

	for {
		line, rest, complete := strings.Cut(data, "\n")
		if !complete {
			r.partial = rest

			return len(content), nil
		}

		r.read(strings.TrimSpace(line))

		data = rest
	}
}

func (r *progressOutput) read(line string) {
	key, value, _ := strings.Cut(line, "=")

	switch key {
	case "out_time_us":
		r.processed = r.number(value) / 1e6
	case "speed":
		r.speed = r.number(strings.TrimSuffix(strings.TrimSpace(value), "x"))
	case "progress":
		if r.processed > 0 {
			r.report(r.processed, r.speed)
		}
	}
}

func (r *progressOutput) number(value string) float64 {
	if value == "N/A" {
		return 0
	}

	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		zerolog.Ctx(r.ctx).Warn().Err(err).Msg("ffmpeg.progress.invalid")

		return 0
	}

	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0
	}

	return max(0, number)
}
