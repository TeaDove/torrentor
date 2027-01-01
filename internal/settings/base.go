package settings

import (
	"regexp"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/serviceutils/settingsutils"
)

type Settings struct {
	StartedAt time.Time

	UnpackDataDir string `env:"UNPACK_DATA_DIR" envDefault:"./data/unpack/"`
	DataDir       string `env:"DATA_DIR" envDefault:"./data/torrent/"`

	URL           string `env:"URL" envDefault:"0.0.0.0:8080"`
	AdminPassword string `env:"ADMIN_PASSWORD"`
	SecureCookies bool   `env:"SECURE_COOKIES" envDefault:"true"`
	BasePath      string `env:"BASE_PATH"`
	HLSMbps       uint16 `env:"HLS_MBPS"`
}

func Load() (Settings, error) {
	config, err := settingsutils.GetSettings[Settings]("TORRENTOR_")
	if err != nil {
		return Settings{}, errors.Wrap(err, "load settings")
	}

	if strings.TrimSpace(config.AdminPassword) == "" {
		return Settings{}, errors.New("set TORRENTOR_ADMIN_PASSWORD")
	}

	config.BasePath, err = normalizeBasePath(config.BasePath)
	if err != nil {
		return Settings{}, errors.Wrap(err, "validate base path")
	}

	config.StartedAt = time.Now().UTC()

	return config, nil
}

func normalizeBasePath(basePath string) (string, error) {
	basePath = strings.TrimSuffix(basePath, "/")
	if basePath == "" {
		return "", nil
	}

	matches, err := regexp.MatchString("^/[a-z][a-z0-9_-]*$", basePath)
	if err != nil {
		return "", errors.Wrap(err, "match base path")
	}

	if !matches || basePath == "/healthz" {
		return "", errors.New("TORRENTOR_BASE_PATH must be a single lowercase path segment other than /healthz")
	}

	return basePath, nil
}
