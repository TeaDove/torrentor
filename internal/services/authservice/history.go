package authservice

import (
	"context"
	"database/sql"
	"time"

	"github.com/cockroachdb/errors"
)

type WatchProgress struct {
	Position   float64 `json:"position"`
	Duration   float64 `json:"duration"`
	Completed  bool    `json:"completed"`
	ObservedAt int64   `json:"observedAt"`
}

type WatchEntry struct {
	TorrentHash string `json:"torrentHash"`
	PathHash    string `json:"pathHash"`
	Title       string `json:"title"`
	UpdatedAt   int64  `json:"updatedAt"`
	WatchProgress
}

func (r *Service) WatchProgress(ctx context.Context, nickname, hash, pathHash string) (*WatchProgress, error) {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return nil, errors.Wrap(err, "resolve history profile")
	}

	var progress WatchProgress

	err = r.db.QueryRowContext(ctx, `
        SELECT position, duration, completed, observed_at FROM watch_history
        WHERE nickname_key = ? AND torrent_hash = ? AND path_hash = ?
    `, nicknameKey, hash, pathHash).Scan(
		&progress.Position, &progress.Duration, &progress.Completed, &progress.ObservedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, errors.Wrap(err, "read watch progress")
	}

	return &progress, nil
}

func (r *Service) SaveWatchProgress(ctx context.Context, nickname string, entry WatchEntry) error {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return errors.Wrap(err, "resolve history profile")
	}

	_, err = r.db.ExecContext(ctx, `
        INSERT INTO watch_history (
            nickname_key, torrent_hash, path_hash, title, position, duration, completed, observed_at, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(nickname_key, torrent_hash, path_hash) DO UPDATE SET
            title = excluded.title,
            position = CASE WHEN excluded.observed_at > observed_at THEN excluded.position ELSE position END,
            duration = CASE WHEN excluded.observed_at > observed_at THEN excluded.duration ELSE duration END,
            completed = MAX(completed, excluded.completed),
            observed_at = MAX(observed_at, excluded.observed_at),
            updated_at = CASE WHEN excluded.observed_at > observed_at THEN excluded.updated_at ELSE updated_at END
        WHERE excluded.observed_at > observed_at OR excluded.completed > completed
    `, nicknameKey, entry.TorrentHash, entry.PathHash, entry.Title, entry.Position, entry.Duration,
		entry.Completed, entry.ObservedAt, time.Now().UnixMilli())

	return errors.Wrap(err, "store watch progress")
}

func (r *Service) WatchHistory(ctx context.Context, nickname string) ([]WatchEntry, error) {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return nil, errors.Wrap(err, "resolve history profile")
	}

	rows, err := r.db.QueryContext(ctx, `
        SELECT torrent_hash, path_hash, title, updated_at, position, duration, completed, observed_at
        FROM watch_history WHERE nickname_key = ?
        ORDER BY updated_at DESC, torrent_hash, path_hash
    `, nicknameKey)
	if err != nil {
		return nil, errors.Wrap(err, "query watch history")
	}

	defer func() { _ = rows.Close() }()

	history := make([]WatchEntry, 0)

	for rows.Next() {
		var entry WatchEntry

		err = rows.Scan(&entry.TorrentHash, &entry.PathHash, &entry.Title, &entry.UpdatedAt,
			&entry.Position, &entry.Duration, &entry.Completed, &entry.ObservedAt)
		if err != nil {
			return nil, errors.Wrap(err, "read watch history entry")
		}

		history = append(history, entry)
	}

	err = rows.Err()
	if err != nil {
		return nil, errors.Wrap(err, "iterate watch history")
	}

	return history, nil
}

func (r *Service) TorrentWatchProgress(ctx context.Context, nickname, hash string) (map[string]WatchProgress, error) {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return nil, errors.Wrap(err, "resolve history profile")
	}

	rows, err := r.db.QueryContext(ctx, `
        SELECT path_hash, position, duration, completed, observed_at FROM watch_history
        WHERE nickname_key = ? AND torrent_hash = ?
    `, nicknameKey, hash)
	if err != nil {
		return nil, errors.Wrap(err, "query torrent watch progress")
	}

	defer func() { _ = rows.Close() }()

	progressByFile := make(map[string]WatchProgress)

	for rows.Next() {
		var (
			pathHash string
			progress WatchProgress
		)

		err = rows.Scan(&pathHash, &progress.Position, &progress.Duration, &progress.Completed, &progress.ObservedAt)
		if err != nil {
			return nil, errors.Wrap(err, "read torrent watch progress")
		}

		progressByFile[pathHash] = progress
	}

	err = rows.Err()
	if err != nil {
		return nil, errors.Wrap(err, "iterate torrent watch progress")
	}

	return progressByFile, nil
}
