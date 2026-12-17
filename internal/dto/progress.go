package dto

type DownloadProgress struct {
	BytesDownloaded int64    `json:"bytesDownloaded"`
	Percent         float64  `json:"percent"`
	BytesPerSecond  float64  `json:"bytesPerSecond"`
	ETASeconds      *float64 `json:"etaSeconds"`
}
