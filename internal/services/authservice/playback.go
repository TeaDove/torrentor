package authservice

import (
	"context"
	"database/sql"
	"time"

	"github.com/cockroachdb/errors"
)

type PlaybackChoice struct {
	Audio    string `json:"audio"`
	Subtitle string `json:"subtitle"`
}

type PlaybackPreferences struct {
	Choice           *PlaybackChoice           `json:"choice,omitempty"`
	AudioLanguage    string                    `json:"audioLanguage,omitempty"`
	SubtitleLanguage string                    `json:"subtitleLanguage,omitempty"`
	SubtitleSize     string                    `json:"subtitleSize,omitempty"`
	SubtitleTiming   map[string]SubtitleTiming `json:"subtitleTiming,omitempty"`
}

func (r *Service) PlaybackPreferences(
	ctx context.Context,
	nickname, torrentHash, pathHash string,
) (PlaybackPreferences, error) {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return PlaybackPreferences{}, errors.Wrap(err, "resolve playback profile")
	}

	subtitleSize, err := r.subtitleSize(ctx, nicknameKey)
	if err != nil {
		return PlaybackPreferences{}, errors.Wrap(err, "read subtitle size")
	}

	timing, err := r.subtitleTimings(ctx, nicknameKey, torrentHash, pathHash)
	if err != nil {
		return PlaybackPreferences{}, errors.Wrap(err, "read subtitle timing")
	}

	preferences := PlaybackPreferences{SubtitleSize: subtitleSize, SubtitleTiming: timing}

	var choice PlaybackChoice

	err = r.db.QueryRowContext(ctx, `
        SELECT audio_id, subtitle_id FROM playback_choices
        WHERE nickname_key = ? AND torrent_hash = ? AND path_hash = ?
    `, nicknameKey, torrentHash, pathHash).Scan(&choice.Audio, &choice.Subtitle)
	if err == nil {
		preferences.Choice = &choice

		return preferences, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return PlaybackPreferences{}, errors.Wrap(err, "read playback choice")
	}

	err = r.db.QueryRowContext(ctx, `
        SELECT
            COALESCE((SELECT audio_language FROM playback_choices
                      WHERE nickname_key = ? AND audio_language <> '' ORDER BY updated_at DESC LIMIT 1), ''),
            COALESCE((SELECT subtitle_language FROM playback_choices
                      WHERE nickname_key = ? AND subtitle_language <> '' ORDER BY updated_at DESC LIMIT 1), '')
    `, nicknameKey, nicknameKey).Scan(&preferences.AudioLanguage, &preferences.SubtitleLanguage)
	if err != nil {
		return PlaybackPreferences{}, errors.Wrap(err, "read preferred playback languages")
	}

	return preferences, nil
}

func (r *Service) SavePlaybackChoice(
	ctx context.Context,
	nickname, torrentHash, pathHash string,
	choice PlaybackChoice,
	audioLanguage, subtitleLanguage string,
) error {
	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return errors.Wrap(err, "resolve playback profile")
	}

	_, err = r.db.ExecContext(ctx, `
        INSERT INTO playback_choices (
            nickname_key, torrent_hash, path_hash, audio_id, subtitle_id, audio_language, subtitle_language, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(nickname_key, torrent_hash, path_hash) DO UPDATE SET
            audio_id = excluded.audio_id, subtitle_id = excluded.subtitle_id,
            audio_language = excluded.audio_language, subtitle_language = excluded.subtitle_language,
            updated_at = excluded.updated_at
        WHERE audio_id <> excluded.audio_id OR subtitle_id <> excluded.subtitle_id
            OR audio_language <> excluded.audio_language OR subtitle_language <> excluded.subtitle_language
    `, nicknameKey, torrentHash, pathHash, choice.Audio, choice.Subtitle,
		audioLanguage, subtitleLanguage, time.Now().UnixNano())

	return errors.Wrap(err, "save playback choice")
}
