package settings

import (
	"time"

	"github.com/cockroachdb/errors"
	"github.com/teadove/teasutils/serviceutils/settingsutils"
)

type Settings struct {
	StartedAt time.Time

	UnpackDataDir string `env:"UNPACK_DATA_DIR" envDefault:"./data/unpack/"`
	DataDir       string `env:"DATA_DIR" envDefault:"./data/torrent/"`

	URL string `env:"URL" envDefault:"0.0.0.0:8080"`
}

func Load() (Settings, error) {
	config, err := settingsutils.GetSettings[Settings]("TORRENTOR_")
	if err != nil {
		return Settings{}, errors.Wrap(err, "load settings")
	}

	config.StartedAt = time.Now().UTC()

	return config, nil
}
