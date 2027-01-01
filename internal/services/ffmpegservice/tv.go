package ffmpegservice

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
)

type tvTrack struct {
	prefix string
	stem   string
	times  []float64
}

type TVStream struct {
	directory string
	video     tvTrack
	audio     tvTrack
}

func NewTVStream(directory, video, audio, track string) (*TVStream, error) {
	videoTrack, err := tvTimeline(directory, video, "video")
	if err != nil {
		return nil, errors.Wrap(err, "read TV video timeline")
	}

	stream := &TVStream{directory: directory, video: videoTrack}
	if track == "" {
		return stream, nil
	}

	id, err := strconv.ParseUint(track, 10, 32)
	if err != nil || strconv.FormatUint(id, 10) != track {
		return nil, errors.New("invalid TV audio track")
	}

	stream.audio, err = tvTimeline(directory, audio, "audio-"+track)
	if err != nil {
		return nil, errors.Wrap(err, "read TV audio timeline")
	}

	return stream, nil
}

func tvTimeline(directory, profile, stem string) (tvTrack, error) {
	if profile != "" && profile != "50" && profile != "80" && profile != "mono" {
		return tvTrack{}, errors.New("invalid TV profile")
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		return tvTrack{}, errors.Wrap(err, "open TV media directory")
	}

	defer func() { _ = root.Close() }()

	content, err := root.ReadFile(filepath.Join(profile, stem+".m3u8"))
	if err != nil {
		return tvTrack{}, errors.Wrap(err, "read TV playlist")
	}

	track := tvTrack{prefix: profile, stem: stem, times: []float64{0}}

	var duration float64

	for line := range strings.SplitSeq(string(content), "\n") {
		line = strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			value, _, _ = strings.Cut(value, ",")

			duration, err = strconv.ParseFloat(value, 64)
			if err != nil {
				return tvTrack{}, errors.Wrap(err, "parse TV duration")
			}
		}

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		index := len(track.times) - 1
		if line != track.filename(index) || !(duration > 0 && duration < 86400) {
			return tvTrack{}, errors.New("invalid TV segment")
		}

		track.times = append(track.times, track.times[index]+duration)
		duration = 0
	}

	if len(track.times) < 2 {
		return tvTrack{}, errors.New("empty TV playlist")
	}

	return track, nil
}

func (t tvTrack) filename(index int) string {
	return fmt.Sprintf("segment-%s-%06d.m4s", t.stem, index)
}

func (t tvTrack) input(first, last int) string {
	var input strings.Builder

	input.WriteString("concat:" + filepath.Join(t.prefix, "init-"+t.stem+".mp4"))

	for index := first; index <= last; index++ {
		input.WriteString("|" + filepath.Join(t.prefix, t.filename(index)))
	}

	return input.String()
}

func (s *TVStream) Playlist() []byte {
	var entries strings.Builder

	target := 1

	for index := range len(s.video.times) - 1 {
		duration := s.video.times[index+1] - s.video.times[index]
		target = max(target, int(math.Ceil(duration-0.0000001)))
		fmt.Fprintf(&entries, "#EXTINF:%.6f,\n%d.ts\n", duration, index)
	}

	const header = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n"

	return fmt.Appendf(nil, header+"%s#EXT-X-ENDLIST\n", target, entries.String())
}

func (s *TVStream) HasSegment(index int) bool {
	return index >= 0 && index < len(s.video.times)-1
}

func (s *TVStream) audioArgs(index int) []string {
	start, end := s.video.times[index], s.video.times[index+1]
	times := s.audio.times
	first := max(0, sort.SearchFloat64s(times, start)-2)
	last := min(len(times)-2, sort.SearchFloat64s(times, end))

	drop := fmt.Sprintf("noise=amount=0:drop=lt(pts*tb\\,%.6f)", start)
	if index+2 < len(s.video.times) {
		drop += fmt.Sprintf("+gte(pts*tb\\,%.6f)", end)
	}

	return []string{"-protocol_whitelist", "file,concat", "-f", "mov", "-i", s.audio.input(first, last),
		"-map", "0:v", "-map", "1:a:0", "-bsf:a", drop}
}

func (s *TVStream) Segment(ctx context.Context, index int) ([]byte, error) {
	if !s.HasSegment(index) {
		return nil, errors.New("invalid TV segment index")
	}

	args := []string{"-nostdin", "-v", "error", "-copyts", "-protocol_whitelist", "file,concat",
		"-f", "mov", "-i", s.video.input(index, index)}

	if s.audio.stem != "" {
		args = append(args, s.audioArgs(index)...)
	} else {
		args = append(args, "-map", "0:v")
	}

	args = append(args, "-c", "copy", "-mpegts_copyts", "1", "-mpegts_flags", "+initial_discontinuity",
		"-muxdelay", "0", "-f", "mpegts", "pipe:1")

	var output tvBuffer

	command := exec.CommandContext(ctx, "ffmpeg", args...)
	command.Dir = s.directory
	command.Stdout = &output

	err := command.Run()
	if err != nil {
		return nil, errors.Wrap(err, "remux TV segment")
	}

	if output.data.Len() == 0 {
		return nil, errors.New("empty TV segment")
	}

	return output.data.Bytes(), nil
}

type tvBuffer struct {
	data bytes.Buffer
}

func (b *tvBuffer) Write(data []byte) (int, error) {
	if b.data.Len()+len(data) > 64<<20 {
		return 0, errors.New("TV segment exceeds buffer limit")
	}

	return b.data.Write(data)
}
