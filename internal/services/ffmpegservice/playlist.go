package ffmpegservice

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

func writeMasterPlaylist(directory string, audio []dto.MediaTrack) error {
	playlist, err := MasterPlaylist(directory, "", "", audio)
	if err != nil {
		return errors.Wrap(err, "build HLS master")
	}

	err = os.WriteFile(filepath.Join(directory, "master.m3u8"), playlist, 0o600)

	return errors.Wrap(err, "write HLS master")
}

func MasterPlaylist(directory, video, audio string, tracks []dto.MediaTrack) ([]byte, error) {
	videoDirectory := filepath.Join(directory, video)

	videoInfo, err := readMediaPlaylist(videoDirectory, videoPlaylist)
	if err != nil {
		return nil, errors.Wrap(err, "measure video bandwidth")
	}

	codec, err := h264PlaylistCodec(videoDirectory)
	if err != nil {
		return nil, errors.Wrap(err, "read video codec")
	}

	var playlist strings.Builder

	playlist.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")

	audioRate, err := addAudioRenditions(&playlist, directory, audio, tracks)
	if err != nil {
		return nil, errors.Wrap(err, "add audio renditions")
	}

	if len(tracks) > 0 {
		codec += ",mp4a.40.2"
	}

	fmt.Fprintf(&playlist, "#EXT-X-STREAM-INF:BANDWIDTH=%d,CODECS=%q", videoInfo.peak+audioRate, codec)

	if len(tracks) > 0 {
		playlist.WriteString(",AUDIO=\"sound\"")
	}

	fmt.Fprintf(&playlist, "\n%s\n", filepath.ToSlash(filepath.Join(video, videoPlaylist)))

	return []byte(playlist.String()), nil
}

func addAudioRenditions(playlist *strings.Builder, directory, audio string, tracks []dto.MediaTrack) (int64, error) {
	var peak int64

	defaultWritten := false

	for _, track := range tracks {
		filename := filepath.Join(audio, "audio-"+track.ID+".m3u8")

		info, err := readMediaPlaylist(directory, filename)
		if err != nil {
			return 0, errors.Wrap(err, "measure audio bandwidth")
		}

		peak = max(peak, info.peak)

		name := "Audio " + track.ID
		if title := cleanHLSLabel(track.Title); title != "" {
			name += " · " + title
		}

		defaultValue := "NO"
		if track.Default && !defaultWritten {
			defaultValue = "YES"
			defaultWritten = true
		}

		fmt.Fprintf(playlist, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"sound\",NAME=%q,DEFAULT=%s,AUTOSELECT=YES",
			name, defaultValue)

		if track.Language != "" {
			fmt.Fprintf(playlist, ",LANGUAGE=%q", track.Language)
		}

		fmt.Fprintf(playlist, ",URI=%q\n", filepath.ToSlash(filename))
	}

	return peak, nil
}

func cleanHLSLabel(label string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || char == '"' || char == '\\' {
			return ' '
		}

		return char
	}, label)
}

func h264PlaylistCodec(directory string) (string, error) {
	content, err := os.ReadFile(filepath.Join(directory, "init-video.mp4"))
	if err != nil {
		return "", errors.Wrap(err, "read video initialization segment")
	}

	index := bytes.Index(content, []byte("avcC"))
	if index < 0 || index+8 > len(content) || content[index+4] != 1 {
		return "", errors.New("H.264 configuration is missing")
	}

	return fmt.Sprintf("avc1.%x", content[index+5:index+8]), nil
}

type mediaPlaylist struct {
	peak      int64
	bytes     int64
	duration  float64
	keyframes []string
}

func readMediaPlaylist(directory, filename string) (mediaPlaylist, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return mediaPlaylist{}, errors.Wrap(err, "open HLS directory")
	}

	defer func() { _ = root.Close() }()

	content, err := root.ReadFile(filename)
	if err != nil {
		return mediaPlaylist{}, errors.Wrap(err, "read media playlist")
	}

	var (
		playlist mediaPlaylist
		duration float64
	)

	lines := bufio.NewScanner(bytes.NewReader(content))

	for lines.Scan() {
		line := lines.Text()

		switch {
		case strings.HasPrefix(line, "#EXTINF:"):
			value, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")

			duration, err = strconv.ParseFloat(value, 64)
			if err != nil {
				return mediaPlaylist{}, errors.Wrap(err, "parse HLS segment duration")
			}
		case line != "" && !strings.HasPrefix(line, "#"):
			if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) || !filepath.IsLocal(line) {
				return mediaPlaylist{}, errors.New("invalid HLS segment")
			}

			info, err := root.Stat(line)
			if err != nil {
				return mediaPlaylist{}, errors.Wrap(err, "stat HLS segment")
			}

			playlist.peak = max(playlist.peak, int64(math.Ceil(float64(info.Size())*8/duration)))
			playlist.bytes += info.Size()
			playlist.keyframes = append(playlist.keyframes, strconv.FormatFloat(playlist.duration, 'f', 6, 64))
			playlist.duration += duration
			duration = 0
		}
	}

	err = lines.Err()
	if err != nil {
		return mediaPlaylist{}, errors.Wrap(err, "scan media playlist")
	}

	if playlist.peak == 0 {
		return mediaPlaylist{}, errors.New("media playlist has no segments")
	}

	return playlist, nil
}
