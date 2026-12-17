package authservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"

	"github.com/cockroachdb/errors"
)

var ErrInvalidSubtitleSize = errors.New("choose small, normal, large or largest for subtitles")

func (r *Service) subtitleSize(ctx context.Context, nicknameKey string) (string, error) {
	var size string

	err := r.db.QueryRowContext(ctx, `
        SELECT size FROM subtitle_preferences WHERE nickname_key = ?
    `, nicknameKey).Scan(&size)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	return size, errors.Wrap(err, "read subtitle preference")
}

func (r *Service) UpdateSubtitleSize(ctx context.Context, nickname, size string) error {
	switch size {
	case "small", "normal", "large", "largest":
	default:
		return ErrInvalidSubtitleSize
	}

	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return errors.Wrap(err, "resolve subtitle profile")
	}

	_, err = r.db.ExecContext(ctx, `
        INSERT INTO subtitle_preferences (nickname_key, size)
        VALUES (?, ?)
        ON CONFLICT(nickname_key) DO UPDATE SET size = excluded.size
        WHERE size <> excluded.size
    `, nicknameKey, size)

	return errors.Wrap(err, "save subtitle preference")
}

type SubtitleTiming struct {
	DelayMs     int           `json:"delayMs"`
	Calibration []SubtitleCue `json:"calibration,omitempty"`
}

type SubtitleCue struct {
	At     float64 `json:"at"`
	Offset float64 `json:"offset"`
}

const MaxSubtitleDelay = 120000

func (r *Service) subtitleTimings(
	ctx context.Context,
	nicknameKey, torrentHash, pathHash string,
) (map[string]SubtitleTiming, error) {
	rows, err := r.db.QueryContext(ctx, `
        SELECT subtitle_id, delay_ms, calibration FROM subtitle_timing
        WHERE nickname_key = ? AND torrent_hash = ? AND path_hash = ?
    `, nicknameKey, torrentHash, pathHash)
	if err != nil {
		return nil, errors.Wrap(err, "query subtitle timing")
	}

	defer func() { _ = rows.Close() }()

	var timings map[string]SubtitleTiming

	for rows.Next() {
		var (
			id, calibration string
			timing          SubtitleTiming
		)

		err = rows.Scan(&id, &timing.DelayMs, &calibration)
		if err != nil {
			return nil, errors.Wrap(err, "read subtitle timing")
		}

		err = json.Unmarshal([]byte(calibration), &timing.Calibration)
		if err != nil {
			return nil, errors.Wrap(err, "parse subtitle calibration")
		}

		if !validSubtitleCalibration(timing.Calibration) {
			return nil, errors.New("invalid subtitle calibration")
		}

		if timings == nil {
			timings = make(map[string]SubtitleTiming)
		}

		timings[id] = timing
	}

	err = rows.Err()
	if err != nil {
		return nil, errors.Wrap(err, "iterate subtitle timing")
	}

	return timings, nil
}

func validSubtitleCalibration(points []SubtitleCue) bool {
	for index, point := range points {
		if point.At < 0 || math.Abs(point.Offset) > MaxSubtitleDelay/1000 {
			return false
		}

		if index > 0 {
			previous := points[index-1]
			if point.At <= previous.At || point.At+point.Offset <= previous.At+previous.Offset {
				return false
			}
		}
	}

	return true
}

func (r *Service) SaveSubtitleDelay(
	ctx context.Context,
	nickname, torrentHash, pathHash, subtitleID string,
	delayMs int,
) error {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return errors.Wrap(err, "resolve subtitle profile")
	}

	_, err = r.db.ExecContext(ctx, `
        INSERT INTO subtitle_timing (nickname_key, torrent_hash, path_hash, subtitle_id, delay_ms)
        VALUES (?, ?, ?, ?, ?)
        ON CONFLICT(nickname_key, torrent_hash, path_hash, subtitle_id) DO UPDATE SET delay_ms = excluded.delay_ms
        WHERE delay_ms <> excluded.delay_ms
    `, nicknameKey, torrentHash, pathHash, subtitleID, delayMs)

	return errors.Wrap(err, "save subtitle delay")
}
