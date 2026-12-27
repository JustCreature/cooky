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

// States of the recipe from a video.
const (
	RecipeNone   = "none" // or finished: then the video has a RecipeID
	RecipeQueued = "queued"
	RecipeFailed = "failed"
)

// MediaDrop is a link to a video that someone sent to the kitchen.
type MediaDrop struct {
	ID          int64     `json:"id"`
	Platform    string    `json:"platform" enum:"youtube,instagram"`
	URL         string    `json:"url,omitempty" doc:"Missing only for old entries: before, a video could be sent without a link"`
	VideoID     string    `json:"video_id,omitempty" doc:"For the YouTube player"`
	Title       string    `json:"title"`
	Caption     string    `json:"caption,omitempty"`
	HasVideo    bool      `json:"has_video" doc:"The video is stored on the server"`
	Thumbnail   string    `json:"thumbnail,omitempty" doc:"Name of an uploaded picture"`
	Download    string    `json:"download" enum:"none,queued,failed"`
	Recipe      string    `json:"recipe" enum:"none,queued,failed" doc:"Queued while Gemini watches the video"`
	RecipeError string    `json:"recipe_error,omitempty" doc:"Why the last recipe failed"`
	RecipeID    *int64    `json:"recipe_id,omitempty" doc:"The recipe that was written from this video"`
	Sender      string    `json:"sender"`
	CreatedAt   time.Time `json:"created_at"`

	Video string `json:"-"` // file name in the media directory
}
