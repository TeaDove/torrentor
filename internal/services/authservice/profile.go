package authservice

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cockroachdb/errors"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const maxNicknameLength = 40

var (
	ErrInvalidNickname    = errors.New("nickname must use 1–40 letters, numbers, spaces, dots, underscores or hyphens")
	ErrInvalidPreferences = errors.New("choose system, light or Gruvbox for the theme")
)

type Preferences struct {
	Theme            string `json:"theme"`
	ShowServiceStats bool   `json:"showServiceStats"`
}

type Profile struct {
	Nickname string `json:"nickname"`
	Preferences
}

func nicknameIdentity(nickname string) (string, string, error) {
	nickname = norm.NFC.String(strings.TrimSpace(nickname))
	if nickname == "" || utf8.RuneCountInString(nickname) > maxNicknameLength {
		return "", "", ErrInvalidNickname
	}

	hasLetterOrNumber := false

	for _, char := range nickname {
		switch {
		case unicode.IsLetter(char), unicode.IsNumber(char):
			hasLetterOrNumber = true
		case unicode.IsMark(char), strings.ContainsRune(" ._-", char):
		default:
			return "", "", ErrInvalidNickname
		}
	}

	if !hasLetterOrNumber {
		return "", "", ErrInvalidNickname
	}

	return nickname, norm.NFC.String(cases.Fold().String(nickname)), nil
}

func scanProfile(row *sql.Row) (Profile, error) {
	var profile Profile

	err := row.Scan(&profile.Nickname, &profile.Theme, &profile.ShowServiceStats)
	if err != nil {
		return Profile{}, errors.Wrap(err, "read profile")
	}

	profile.Theme = normalizeTheme(profile.Theme)

	return profile, nil
}

func normalizeTheme(theme string) string {
	if theme == "dark" {
		return "gruvbox"
	}

	return theme
}

func (r *Service) UpdatePreferences(ctx context.Context, nickname string, preferences Preferences) (Profile, error) {
	preferences.Theme = normalizeTheme(preferences.Theme)

	switch preferences.Theme {
	case "system", "light", "gruvbox":
	default:
		return Profile{}, ErrInvalidPreferences
	}

	_, nicknameKey, err := nicknameIdentity(nickname)
	if err != nil {
		return Profile{}, errors.Wrap(err, "resolve profile nickname")
	}

	row := r.db.QueryRowContext(ctx, `
        UPDATE profiles
        SET theme = ?, show_service_stats = ?
        WHERE nickname_key = ?
        RETURNING nickname, theme, show_service_stats
    `, preferences.Theme, preferences.ShowServiceStats, nicknameKey)

	return scanProfile(row)
}
