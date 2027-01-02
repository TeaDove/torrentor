package dto

type PrepareStats struct {
	SubtitlesRunning int    `json:"subtitlesRunning,omitempty"`
	Percent          *int   `json:"percent,omitempty"`
	ETASeconds       *int64 `json:"etaSeconds,omitempty"`
	Running          int    `json:"running"`
	Queued           int    `json:"queued"`
	Ready            int    `json:"ready"`
	Failed           int    `json:"failed"`
	Blocked          int    `json:"blocked"`
}
