package authservice

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/rs/zerolog"
)

const sessionLifetime = 7 * 24 * time.Hour

var (
	ErrInvalidCredentials = errors.New("incorrect shared password")
	ErrInvalidSession     = errors.New("sign in to continue")
)

type Session struct {
	Profile   Profile
	Token     string
	ExpiresAt time.Time
}

func (r *Service) Login(ctx context.Context, nickname, password, previousToken string) (Session, error) {
	passwordDigest := sha256.Sum256([]byte(password))
	if subtle.ConstantTimeCompare(passwordDigest[:], r.password[:]) != 1 {
		return Session{}, ErrInvalidCredentials
	}

	nickname, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return Session{}, errors.Wrap(err, "validate nickname")
	}

	var random [sha256.Size]byte

	_, err = rand.Read(random[:])
	if err != nil {
		return Session{}, errors.Wrap(err, "generate session token")
	}

	token := hex.EncodeToString(random[:])
	now := time.Now()

	session := Session{Token: token, ExpiresAt: now.Add(sessionLifetime)}

	transaction, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, errors.Wrap(err, "begin login")
	}

	defer func() {
		rollbackErr := transaction.Rollback()
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			zerolog.Ctx(ctx).Error().Err(rollbackErr).Msg("authentication.login.rollback.failed")
		}
	}()

	session.Profile, err = createOrLoadProfile(ctx, transaction, nickname, nicknameKey)
	if err != nil {
		return Session{}, errors.Wrap(err, "load login profile")
	}

	_, err = transaction.ExecContext(ctx, `
        DELETE FROM sessions WHERE expires_at <= ? OR token_digest = ?
    `, now.Unix(), r.tokenDigest(previousToken))
	if err != nil {
		return Session{}, errors.Wrap(err, "remove previous sessions")
	}

	_, err = transaction.ExecContext(ctx, `
        INSERT INTO sessions (token_digest, nickname_key, expires_at) VALUES (?, ?, ?)
    `, r.tokenDigest(token), nicknameKey, session.ExpiresAt.Unix())
	if err != nil {
		return Session{}, errors.Wrap(err, "store session")
	}

	err = transaction.Commit()
	if err != nil {
		return Session{}, errors.Wrap(err, "commit login")
	}

	return session, nil
}

func createOrLoadProfile(ctx context.Context, transaction *sql.Tx, nickname, nicknameKey string) (Profile, error) {
	_, err := transaction.ExecContext(ctx, `
        INSERT INTO profiles (nickname_key, nickname)
        VALUES (?, ?)
        ON CONFLICT(nickname_key) DO NOTHING
    `, nicknameKey, nickname)
	if err != nil {
		return Profile{}, errors.Wrap(err, "create profile")
	}

	row := transaction.QueryRowContext(ctx, `
        SELECT nickname, theme, show_service_stats FROM profiles WHERE nickname_key = ?
    `, nicknameKey)

	return scanProfile(row)
}

func (r *Service) SessionProfile(ctx context.Context, token string) (Profile, error) {
	digest := r.tokenDigest(token)
	if digest == nil {
		return Profile{}, ErrInvalidSession
	}

	row := r.db.QueryRowContext(ctx, `
        SELECT profiles.nickname, profiles.theme, profiles.show_service_stats
        FROM sessions JOIN profiles USING (nickname_key)
        WHERE sessions.token_digest = ? AND sessions.expires_at > ?
    `, digest, time.Now().Unix())

	profile, err := scanProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrInvalidSession
	}

	return profile, errors.Wrap(err, "load session")
}

func (r *Service) Logout(ctx context.Context, token string) error {
	digest := r.tokenDigest(token)
	if digest == nil {
		return nil
	}

	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_digest = ?", digest)

	return errors.Wrap(err, "remove session")
}

func (r *Service) tokenDigest(token string) []byte {
	if len(token) != hex.EncodedLen(sha256.Size) {
		return nil
	}

	value, err := hex.DecodeString(token)
	if err != nil {
		return nil
	}

	digest := hmac.New(sha256.New, r.password[:])
	_, _ = digest.Write(value)

	return digest.Sum(nil)
}
