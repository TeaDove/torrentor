package authservice

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"

	"github.com/cockroachdb/errors"
)

const schema = `
CREATE TABLE IF NOT EXISTS profiles (
    nickname_key TEXT PRIMARY KEY NOT NULL,
    nickname TEXT NOT NULL,
    theme TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('system', 'light', 'dark')),
    show_service_stats INTEGER NOT NULL DEFAULT 1 CHECK (show_service_stats IN (0, 1))
);
CREATE TABLE IF NOT EXISTS sessions (
    token_digest BLOB PRIMARY KEY NOT NULL,
    nickname_key TEXT NOT NULL REFERENCES profiles(nickname_key),
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_expiration ON sessions (expires_at);
CREATE TABLE IF NOT EXISTS playback_choices (
    nickname_key TEXT NOT NULL REFERENCES profiles(nickname_key),
    torrent_hash TEXT NOT NULL,
    path_hash TEXT NOT NULL,
    audio_id TEXT NOT NULL,
    subtitle_id TEXT NOT NULL,
    audio_language TEXT NOT NULL,
    subtitle_language TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (nickname_key, torrent_hash, path_hash)
);
CREATE INDEX IF NOT EXISTS playback_choices_recent ON playback_choices (nickname_key, updated_at DESC);
CREATE TABLE IF NOT EXISTS watch_history (
    nickname_key TEXT NOT NULL REFERENCES profiles(nickname_key),
    torrent_hash TEXT NOT NULL,
    path_hash TEXT NOT NULL,
    title TEXT NOT NULL,
    position REAL NOT NULL,
    duration REAL NOT NULL,
    completed INTEGER NOT NULL CHECK (completed IN (0, 1)),
    observed_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (nickname_key, torrent_hash, path_hash)
);
CREATE INDEX IF NOT EXISTS watch_history_recent ON watch_history (nickname_key, updated_at DESC);
CREATE TABLE IF NOT EXISTS subtitle_preferences (
    nickname_key TEXT PRIMARY KEY NOT NULL REFERENCES profiles(nickname_key),
    size TEXT NOT NULL CHECK (size IN ('small', 'normal', 'large', 'largest'))
);
CREATE TABLE IF NOT EXISTS subtitle_timing (
    nickname_key TEXT NOT NULL REFERENCES profiles(nickname_key),
    torrent_hash TEXT NOT NULL,
    path_hash TEXT NOT NULL,
    subtitle_id TEXT NOT NULL,
    delay_ms INTEGER NOT NULL DEFAULT 0 CHECK (delay_ms BETWEEN -120000 AND 120000),
    calibration TEXT NOT NULL DEFAULT '[]',
    PRIMARY KEY (nickname_key, torrent_hash, path_hash, subtitle_id)
);
`

type Service struct {
	db       *sql.DB
	password [sha256.Size]byte
}

func New(ctx context.Context, dataDir, password string) (*Service, error) {
	err := os.MkdirAll(dataDir, 0o750)
	if err != nil {
		return nil, errors.Wrap(err, "create authentication directory")
	}

	path, err := filepath.Abs(filepath.Join(dataDir, ".torrentor-auth.sqlite"))
	if err != nil {
		return nil, errors.Wrap(err, "resolve authentication database path")
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, errors.Wrap(err, "create authentication database")
	}

	err = file.Close()
	if err != nil {
		return nil, errors.Wrap(err, "close authentication database file")
	}

	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=foreign_keys%281%29"}

	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, errors.Wrap(err, "open authentication database")
	}

	db.SetMaxOpenConns(1)

	_, err = db.ExecContext(ctx, schema)
	if err != nil {
		return nil, errors.Wrap(errors.Join(err, db.Close()), "initialize authentication database")
	}

	err = upgradeProfileTheme(ctx, db)
	if err != nil {
		return nil, errors.Wrap(errors.Join(err, db.Close()), "upgrade authentication database")
	}

	return &Service{db: db, password: sha256.Sum256([]byte(password))}, nil
}

func (r *Service) Close() error {
	return errors.Wrap(r.db.Close(), "close authentication database")
}
