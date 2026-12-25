package domain

import "time"

// Media platforms.
const (
	PlatformYouTube   = "youtube"
	PlatformInstagram = "instagram"
)

// Download states of a reel.
const (
	DownloadNone   = "none"
	DownloadQueued = "queued"
	DownloadFailed = "failed"
)

// MediaDrop is a video that someone sent to the kitchen.
type MediaDrop struct {
	ID        int64     `json:"id"`
	Platform  string    `json:"platform" enum:"youtube,instagram"`
	URL       string    `json:"url,omitempty" doc:"Missing when the video itself was sent"`
	VideoID   string    `json:"video_id,omitempty" doc:"For the YouTube player"`
	Title     string    `json:"title"`
	Caption   string    `json:"caption,omitempty"`
	HasVideo  bool      `json:"has_video" doc:"The video is stored on the server"`
	Thumbnail string    `json:"thumbnail,omitempty" doc:"Name of an uploaded picture"`
	Download  string    `json:"download" enum:"none,queued,failed"`
	Sender    string    `json:"sender"`
	CreatedAt time.Time `json:"created_at"`

	Video string `json:"-"` // file name in the media directory
}
