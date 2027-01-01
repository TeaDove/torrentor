package webapi

import (
	"time"

	"github.com/cockroachdb/errors"
	"github.com/gofiber/fiber/v3"

	"github.com/teadove/torrentor/internal/services/authservice"
)

const (
	maxWatchClockSkew = time.Minute
	watchEndTolerance = 1
)

func (r *Presentation) watchHistory(c fiber.Ctx) error {
	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	history, err := r.authService.WatchHistory(c.Context(), profile.Nickname)
	if err != nil {
		return authenticationFailure(c, err)
	}

	available := r.torrentorService.WatchableFiles()

	type historyEntry struct {
		authservice.WatchEntry
		Available   bool `json:"available"`
		HasEpisodes bool `json:"hasEpisodes"`
	}

	entries := make([]historyEntry, 0, len(history))

	for _, entry := range history {
		entries = append(entries, historyEntry{
			WatchEntry:  entry,
			Available:   available[entry.TorrentHash][entry.PathHash],
			HasEpisodes: len(available[entry.TorrentHash]) > 1,
		})
	}

	return c.JSON(entries)
}

func (r *Presentation) watchProgress(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	if !file.IsVideo() || !file.Completed {
		return fiber.ErrNotFound
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	progress, err := r.authService.WatchProgress(
		c.Context(), profile.Nickname, file.Torrent.InfoHash.String(), file.PathHash,
	)
	if err != nil {
		return authenticationFailure(c, err)
	}

	return c.JSON(progress)
}

func (r *Presentation) saveWatchProgress(c fiber.Ctx) error {
	file, err := r.findTorrentFile(c)
	if err != nil {
		return errors.WithStack(err)
	}

	if !file.IsVideo() || !file.Completed {
		return fiber.ErrNotFound
	}

	progress, err := readAuthJSON[authservice.WatchProgress](c)
	if err != nil {
		return errors.WithStack(err)
	}

	maxObservation := time.Now().Add(maxWatchClockSkew).UnixMilli()
	if progress.Duration <= 0 || progress.Position < 0 || progress.Position > progress.Duration ||
		(progress.Completed && progress.Position+watchEndTolerance < progress.Duration) ||
		progress.ObservedAt <= 0 || progress.ObservedAt > maxObservation {
		return fiber.NewError(fiber.StatusBadRequest, "invalid watch progress")
	}

	profile := fiber.Locals[authservice.Profile](c, sessionProfileKey{})

	err = r.authService.SaveWatchProgress(c.Context(), profile.Nickname, authservice.WatchEntry{
		TorrentHash: file.Torrent.InfoHash.String(), PathHash: file.PathHash, Title: file.Name, WatchProgress: progress,
	})
	if err != nil {
		return authenticationFailure(c, err)
	}

	return c.SendStatus(fiber.StatusNoContent)
}
