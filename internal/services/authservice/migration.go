package authservice

import (
	"context"
	"database/sql"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
)

const gruvboxSchemaVersion = 1

func upgradeProfileTheme(ctx context.Context, db *sql.DB) error {
	var version int

	err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	if err != nil {
		return errors.Wrap(err, "read authentication schema version")
	}

	if version >= gruvboxSchemaVersion {
		return nil
	}

	_, err = db.ExecContext(ctx, "PRAGMA foreign_keys = OFF")
	if err != nil {
		return errors.Wrap(err, "suspend foreign key enforcement for migration")
	}

	err = migrateProfiles(ctx, db)
	if err != nil {
		return errors.Wrap(err, "migrate profile themes")
	}

	_, err = db.ExecContext(ctx, "PRAGMA foreign_keys = ON")

	return errors.Wrap(err, "resume foreign key enforcement")
}

func migrateProfiles(ctx context.Context, db *sql.DB) error {
	transaction, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin profile migration")
	}

	defer func() {
		rollbackErr := transaction.Rollback()
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			zerolog.Ctx(ctx).Error().Err(rollbackErr).Msg("authentication.migration.rollback.failed")
		}
	}()

	_, err = transaction.ExecContext(ctx, `
        CREATE TABLE profiles_with_gruvbox (
            nickname_key TEXT PRIMARY KEY NOT NULL,
            nickname TEXT NOT NULL,
            theme TEXT NOT NULL DEFAULT 'gruvbox' CHECK (theme IN ('system', 'light', 'dark', 'gruvbox')),
            show_service_stats INTEGER NOT NULL DEFAULT 1 CHECK (show_service_stats IN (0, 1))
        );
        INSERT INTO profiles_with_gruvbox (nickname_key, nickname, theme, show_service_stats)
        SELECT nickname_key, nickname, theme, show_service_stats FROM profiles;
        DROP TABLE profiles;
        ALTER TABLE profiles_with_gruvbox RENAME TO profiles;
        PRAGMA user_version = 1;
    `)
	if err != nil {
		return errors.Wrap(err, "replace profile table")
	}

	var brokenReferences bool

	err = transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&brokenReferences)
	if err != nil {
		return errors.Wrap(err, "check profile references")
	}

	if brokenReferences {
		return errors.New("profile migration would leave broken references")
	}

	return errors.Wrap(transaction.Commit(), "commit profile migration")
}
