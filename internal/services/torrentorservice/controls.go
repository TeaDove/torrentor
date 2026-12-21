package torrentorservice

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

var (
	ErrDownloadNotFound = errors.New("torrent not found")
	ErrFileNotFound     = errors.New("file not found")
)

type downloadControls struct {
	SeedingPaused bool                      `json:"seedingPaused,omitempty"`
	Paused        bool                      `json:"paused"`
	Torrents      map[string]torrentControl `json:"torrents,omitempty"`
}

type torrentControl struct {
	Prepare       dto.PrepareOptions `json:"prepare,omitzero"`
	SeedingPaused bool               `json:"seedingPaused,omitempty"`
	Paused        bool               `json:"paused"`
	PriorityFiles []string           `json:"priorityFiles,omitempty"`
}

func (r *Service) downloadControlsPath() string {
	return filepath.Join(r.metadataDir, "download-controls.json")
}

func (r *Service) loadDownloadControls() error {
	content, err := os.ReadFile(r.downloadControlsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return errors.Wrap(err, "read download controls")
	}

	return errors.Wrap(json.Unmarshal(content, &r.controls), "decode download controls")
}

func (r *Service) saveDownloadControls(ctx context.Context, controls downloadControls) error {
	err := writeMetadataFile(ctx, r.downloadControlsPath(), func(writer io.Writer) error {
		return errors.Wrap(json.NewEncoder(writer).Encode(controls), "encode download controls")
	})
	if err != nil {
		return errors.Wrap(err, "save download controls")
	}

	r.controls = controls

	return nil
}

func (r *Service) saveTorrentControl(ctx context.Context, infoHash metainfo.Hash, control torrentControl) error {
	controls := r.controls
	controls.Torrents = make(map[string]torrentControl, len(r.controls.Torrents)+1)
	maps.Copy(controls.Torrents, r.controls.Torrents)

	hasTransferControl := control.Paused || control.SeedingPaused || len(control.PriorityFiles) > 0
	if hasTransferControl || control.Prepare != (dto.PrepareOptions{}) {
		controls.Torrents[infoHash.String()] = control
	} else {
		delete(controls.Torrents, infoHash.String())
	}

	return errors.Wrap(r.saveDownloadControls(ctx, controls), "save torrent control")
}

func (r *Service) SetAllPaused(ctx context.Context, paused bool) error {
	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	if r.controls.Paused == paused {
		return nil
	}

	controls := r.controls
	controls.Paused = paused

	err := r.saveDownloadControls(ctx, controls)
	if err != nil {
		return errors.Wrap(err, "set global download pause")
	}

	for infoHash, download := range r.hashToTorrent {
		if !download.removing {
			download.applyDownloadControl(paused, controls.Torrents[infoHash.String()])
		}
	}

	return nil
}

func (r *Service) SetTorrentPaused(ctx context.Context, infoHash metainfo.Hash, paused bool) error {
	err := r.updateTorrentControl(ctx, infoHash, "", func(control *torrentControl) {
		control.Paused = paused
	})

	return errors.Wrap(err, "set torrent pause")
}

func (r *Service) SetAllSeedingPaused(ctx context.Context, paused bool) error {
	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	if r.controls.SeedingPaused == paused {
		return nil
	}

	controls := r.controls
	controls.SeedingPaused = paused

	err := r.saveDownloadControls(ctx, controls)
	if err != nil {
		return errors.Wrap(err, "set global seeding pause")
	}

	for infoHash, download := range r.hashToTorrent {
		if !download.removing {
			download.applyUploadControl(paused, controls.Torrents[infoHash.String()])
		}
	}

	return nil
}

func (r *Service) SetTorrentSeedingPaused(ctx context.Context, infoHash metainfo.Hash, paused bool) error {
	err := r.updateTorrentControl(ctx, infoHash, "", func(control *torrentControl) {
		control.SeedingPaused = paused
	})

	return errors.Wrap(err, "set torrent seeding pause")
}

func (r *Service) SetFilePriority(
	ctx context.Context,
	infoHash metainfo.Hash,
	pathHash string,
	prioritized bool,
) error {
	if pathHash == "" {
		return ErrFileNotFound
	}

	err := r.updateTorrentControl(ctx, infoHash, pathHash, func(control *torrentControl) {
		index := slices.Index(control.PriorityFiles, pathHash)
		if (index >= 0) == prioritized {
			return
		}

		files := slices.Clone(control.PriorityFiles)
		if prioritized {
			files = append(files, pathHash)
			control.PriorityFiles = files

			return
		}

		control.PriorityFiles = slices.Delete(files, index, index+1)
	})

	return errors.Wrap(err, "set file priority")
}

func (r *Service) updateTorrentControl(
	ctx context.Context,
	infoHash metainfo.Hash,
	pathHash string,
	update func(*torrentControl),
) error {
	r.hashToTorrentMu.Lock()
	defer r.hashToTorrentMu.Unlock()

	download := r.hashToTorrent[infoHash]
	if download == nil || download.removing {
		return ErrDownloadNotFound
	}

	if pathHash != "" && download.entity.FileHashMap[pathHash] == nil {
		return ErrFileNotFound
	}

	previous := r.controls.Torrents[infoHash.String()]
	control := previous

	update(&control)

	downloadChanged := previous.Paused != control.Paused || !slices.Equal(previous.PriorityFiles, control.PriorityFiles)
	uploadChanged := previous.SeedingPaused != control.SeedingPaused

	prepareChanged := previous.Prepare != control.Prepare

	if !downloadChanged && !uploadChanged && !prepareChanged {
		return nil
	}

	err := r.saveTorrentControl(ctx, infoHash, control)
	if err != nil {
		return errors.Wrap(err, "update torrent control")
	}

	if downloadChanged {
		download.applyDownloadControl(r.controls.Paused, control)
	}

	if uploadChanged {
		download.applyUploadControl(r.controls.SeedingPaused, control)
	}

	if prepareChanged {
		for _, file := range download.entity.FlatFiles() {
			r.reconcilePlaybackLocked(download, file)
		}
	}

	return nil
}

func (d *activeDownload) hasPendingPriority(control torrentControl) bool {
	for _, pathHash := range control.PriorityFiles {
		file := d.entity.FileHashMap[pathHash]
		if file != nil && !file.Completed && !fileVerified(file.Obj) {
			return true
		}
	}

	return false
}

func (d *activeDownload) applyDownloadControl(allPaused bool, control torrentControl) {
	d.entity.Obj.DisallowDataDownload()
	d.entity.Paused = control.Paused
	d.entity.DownloadPaused = allPaused || control.Paused

	d.setFilePriorities(control, d.hasPendingPriority(control))

	if !d.entity.DownloadPaused {
		d.entity.Obj.AllowDataDownload()
	}

	d.sampleProgress(time.Now(), true)
}

func (d *activeDownload) applyUploadControl(allPaused bool, control torrentControl) {
	d.entity.SeedingPaused = control.SeedingPaused
	d.entity.UploadPaused = allPaused || control.SeedingPaused

	if d.entity.UploadPaused {
		d.entity.Obj.DisallowDataUpload()

		return
	}

	d.entity.Obj.AllowDataUpload()
}

func (d *activeDownload) setFilePriorities(control torrentControl, prioritizing bool) {
	d.prioritizing = prioritizing

	priorityFiles := make(map[string]struct{}, len(control.PriorityFiles))
	for _, pathHash := range control.PriorityFiles {
		priorityFiles[pathHash] = struct{}{}
	}

	for pathHash, file := range d.entity.FileHashMap {
		_, file.Priority = priorityFiles[pathHash]
		file.Queued = prioritizing && !file.Priority

		priority := torrent.PiecePriorityNormal
		if file.Queued {
			priority = torrent.PiecePriorityNone
		}

		file.Obj.SetPriority(priority)
	}
}

func (r *Service) SetTorrentPrepare(ctx context.Context, infoHash metainfo.Hash, options dto.PrepareOptions) error {
	err := r.updateTorrentControl(ctx, infoHash, "", func(control *torrentControl) {
		control.Prepare = options
	})

	return errors.Wrap(err, "set torrent prepare profiles")
}
