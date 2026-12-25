// Package youtube finds out what is behind a YouTube link. It needs no API key.
package youtube

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const maxPicture = 5 << 20

var id = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// VideoID returns the id of the video that a link points to, or an empty string.
func VideoID(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	path := strings.Split(strings.Trim(u.Path, "/"), "/")
	var found string
	switch strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "m.") {
	case "youtu.be":
		found = path[0]
	case "youtube.com", "music.youtube.com", "youtube-nocookie.com":
		if path[0] == "watch" {
			found = u.Query().Get("v")
		} else if len(path) > 1 && (path[0] == "shorts" || path[0] == "live" || path[0] == "embed") {
			found = path[1]
		}
	}
	if !id.MatchString(found) {
		return ""
	}
	return found
}

// WatchURL is the standard address of a video.
func WatchURL(videoID string) string { return "https://www.youtube.com/watch?v=" + videoID }

// Client reads public information about videos.
type Client struct {
	HTTP          *http.Client
	BaseURL       string
	ThumbnailsURL string
}

// Title returns the title and channel of a video.
func (c *Client) Title(ctx context.Context, videoID string) (string, error) {
	data, err := c.get(ctx, c.BaseURL+"/oembed?format=json&url="+url.QueryEscape(WatchURL(videoID)))
	if err != nil {
		return "", err
	}
	var info struct {
		Title  string `json:"title"`
		Author string `json:"author_name"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return "", fmt.Errorf("youtube: %w", err)
	}
	if info.Author == "" {
		return info.Title, nil
	}
	return info.Title + " · " + info.Author, nil
}

// Thumbnail downloads the preview picture of a video.
func (c *Client) Thumbnail(ctx context.Context, videoID string) ([]byte, error) {
	return c.get(ctx, c.ThumbnailsURL+"/vi/"+videoID+"/hqdefault.jpg")
}

func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("youtube: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube: %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxPicture))
}
