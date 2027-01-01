package webapi

import (
	"bytes"
	_ "embed"
	"strconv"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/dto"
	"github.com/teadove/torrentor/internal/services/authservice"
	"github.com/teadove/torrentor/internal/services/torrentorservice"
)

//go:embed web/tv.html
var tvHTML string

type tvView struct {
	Base     string
	Nickname string
	Torrents []*dto.TorrentEntity
	Torrent  *dto.TorrentEntity
	File     *dto.FileEntity
	Player   tvPlayback
}

func tvClass(c fiber.Ctx) string {
	agent := strings.ToLower(c.Get(fiber.HeaderUserAgent))
	if strings.Contains(agent, "netcast") {
		return "tv"
	}

	if !strings.Contains(agent, "web0s") && !strings.Contains(agent, "webos") {
		return ""
	}

	_, version, found := strings.Cut(agent, "chrome/")
	if !found {
		return "tv"
	}

	major, _, _ := strings.Cut(version, ".")

	number, err := strconv.Atoi(major)
	if err != nil || number < 85 {
		return "tv"
	}

	return ""
}

func (r *Presentation) tvLibrary(c fiber.Ctx) error {
	if c.Params("infoHash") == "" {
		return r.showTV(c, tvView{Torrents: r.torrentorService.ListOpenTorrents()})
	}

	hash, err := getInfoHashParams(c)
	if err != nil {
		return errors.WithStack(err)
	}

	torrent, ok := r.torrentorService.GetTorrentByInfoHash(hash)
	if !ok {
		return fiber.NewError(fiber.StatusNotFound, torrentNotFoundMessage)
	}

	return r.showTV(c, tvView{Torrent: torrent})
}

func (r *Presentation) showTV(c fiber.Ctx, view tvView) error {
	view.Base = r.basePath + "/"
	view.Nickname = fiber.Locals[authservice.Profile](c, sessionProfileKey{}).Nickname

	var page bytes.Buffer

	err := r.tvTemplate.Execute(&page, view)
	if err != nil {
		return errors.Wrap(err, "render TV page")
	}

	c.Set(fiber.HeaderCacheControl, noStore)
	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")

	return c.Send(page.Bytes())
}

type tvPlayback struct {
	Source    string
	Endpoint  string
	Reduced   bool
	Saver     bool
	Mono      bool
	Audio     []tvOption
	Subtitles []tvOption
	Resume    float64
	Clock     int64
}

type tvOption struct {
	ID       string
	Label    string
	Language string
	Selected bool
	Source   string
}

func (r *Presentation) tvWatch(c fiber.Ctx, file *dto.FileEntity) error {
	nickname := fiber.Locals[authservice.Profile](c, sessionProfileKey{}).Nickname
	hash := file.Torrent.InfoHash.String()

	progress, err := r.authService.WatchProgress(c.Context(), nickname, hash, file.PathHash)
	if err != nil {
		return authenticationFailure(c, err)
	}

	view := tvView{File: file}
	view.Player.Endpoint = "api/torrents/" + hash + "/files/" + file.PathHash
	view.Player.Clock = time.Now().UnixMilli()

	if progress != nil && progress.Position+1 < progress.Duration {
		view.Player.Resume = progress.Position
	}

	info, err := r.torrentorService.Playback(file)
	if err != nil {
		return playbackError(err)
	}

	if info.Media != nil && info.State == torrentorservice.PlaybackReady {
		prefs, err := r.authService.PlaybackPreferences(c.Context(), nickname, hash, file.PathHash)
		if err != nil {
			return authenticationFailure(c, err)
		}

		view.Player.selectTracks(info, prefs)
	}

	return r.showTV(c, view)
}

func (p *tvPlayback) selectTracks(info torrentorservice.Playback, prefs authservice.PlaybackPreferences) {
	audio, subtitles := "", ""
	if prefs.Choice != nil {
		audio, subtitles = prefs.Choice.Audio, prefs.Choice.Subtitle
	}

	p.Reduced = info.Profiles[torrentorservice.VideoReduced].State == torrentorservice.PlaybackReady
	p.Saver = info.Profiles[torrentorservice.VideoSaver].State == torrentorservice.PlaybackReady
	p.Mono = info.Profiles[torrentorservice.AudioMono].State == torrentorservice.PlaybackReady
	p.Audio = tvOptions(info.Media.Audio, audio, prefs.AudioLanguage, "")

	if prefs.Choice == nil || subtitles != "" {
		p.Subtitles = tvOptions(info.Media.Subtitles, subtitles, prefs.SubtitleLanguage, p.Endpoint)
	} else {
		p.Subtitles = tvOptions(info.Media.Subtitles, "", "", p.Endpoint)
		for index := range p.Subtitles {
			p.Subtitles[index].Selected = false
		}
	}

	track := "none"

	for _, choice := range p.Audio {
		if choice.Selected {
			track = choice.ID
		}
	}

	p.Source = p.Endpoint + "/playback/tv/original/original/" + track + "/index.m3u8"
}

func tvOptions(tracks []dto.MediaTrack, saved, language, endpoint string) []tvOption {
	options := make([]tvOption, 0, len(tracks))
	best, priority := -1, 0

	for index, track := range tracks {
		if !track.Available {
			continue
		}

		label := strings.Trim(strings.Join([]string{track.Language, track.Title}, " · "), " ·")
		if label == "" {
			label = "Track " + strconv.Itoa(index+1)
		}

		choice := tvOption{ID: track.ID, Label: label, Language: track.Language}
		if endpoint != "" {
			choice.Source = endpoint + "/playback/media/subtitle-" + track.ID + ".vtt"
			if track.External {
				choice.Source = endpoint + "/playback/subtitles/" + strings.TrimPrefix(track.ID, "file-")
			}
		}

		score := 0

		switch {
		case saved == track.ID:
			score = 4
		case language != "" && track.Language == language:
			score = 3
		case track.Default:
			score = 2
		case endpoint == "":
			score = 1
		}

		if score > priority {
			best, priority = len(options), score
		}

		options = append(options, choice)
	}

	if best >= 0 {
		options[best].Selected = true
	}

	return options
}
