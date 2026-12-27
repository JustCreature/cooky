// Package spotify controls playback through the Spotify Web API.
package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const defaultRetry = 30 * time.Second

// LimitError means that Spotify wants fewer requests.
type LimitError struct{ Wait time.Duration }

func (e *LimitError) Error() string {
	return fmt.Sprintf("spotify: too many requests, wait %s", e.Wait)
}

// Unwrap lets endpoints answer that the service is unavailable.
func (e *LimitError) Unwrap() error { return domain.ErrUnavailable }

// Client talks to Spotify for the accounts of the household, one at a time.
type Client struct {
	HTTP        *http.Client
	AccountsURL string
	APIURL      string
	ClientID    string
	RedirectURL string // must be registered in the Spotify dashboard
	File        string // where the sign-ins are stored
	Now         func() time.Time

	mu           sync.Mutex
	stored       *signIns // nil until it was read
	logins       map[string]login
	limitedUntil time.Time // no requests before this moment
}

// Playback is what plays now, and how much of it is left.
type Playback struct {
	domain.Music
	Left time.Duration
}

type device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Active    bool   `json:"is_active"`
	Volume    int    `json:"volume_percent"`
	HasVolume bool   `json:"supports_volume"`
}

type image struct {
	URL   string `json:"url"`
	Width int    `json:"width"`
}

// Playback returns what plays now. Everything is empty when no speaker is active.
func (c *Client) Playback(ctx context.Context) (Playback, error) {
	var answer struct {
		Playing  bool   `json:"is_playing"`
		Progress int64  `json:"progress_ms"`
		Device   device `json:"device"`
		Item     *struct {
			Name     string  `json:"name"`
			Duration int64   `json:"duration_ms"`
			Images   []image `json:"images"` // episodes
			Artists  []struct {
				Name string `json:"name"`
			} `json:"artists"`
			Album struct {
				Images []image `json:"images"`
			} `json:"album"`
			Show struct {
				Name string `json:"name"`
			} `json:"show"`
		} `json:"item"`
	}
	if err := c.call(ctx, http.MethodGet, "?additional_types=track,episode", nil, &answer); err != nil {
		return Playback{}, err
	}
	p := Playback{Music: domain.Music{Playing: answer.Playing, Speaker: domain.Speaker(answer.Device)}}
	if item := answer.Item; item != nil {
		var names []string
		for _, artist := range item.Artists {
			names = append(names, artist.Name)
		}
		p.Title, p.Artist = item.Name, strings.Join(names, ", ")
		if p.Artist == "" {
			p.Artist = item.Show.Name
		}
		p.Artwork = cover(append(item.Album.Images, item.Images...))
		p.Left = time.Duration(item.Duration-answer.Progress) * time.Millisecond
	}
	return p, nil
}

// cover picks the smallest picture that is still sharp at 40 points on an iPad.
func cover(images []image) string {
	best := image{}
	for _, img := range images {
		if best.URL == "" || (img.Width >= 80 && img.Width < best.Width) || (best.Width < 80 && img.Width > best.Width) {
			best = img
		}
	}
	return best.URL
}

// Speakers lists the devices that are online.
func (c *Client) Speakers(ctx context.Context) ([]domain.Speaker, error) {
	var answer struct {
		Devices []device `json:"devices"`
	}
	if err := c.call(ctx, http.MethodGet, "/devices", nil, &answer); err != nil {
		return nil, err
	}
	speakers := []domain.Speaker{}
	for _, d := range answer.Devices {
		if d.ID != "" { // devices without an id cannot be controlled
			speakers = append(speakers, domain.Speaker(d))
		}
	}
	return speakers, nil
}

// Play continues the music.
func (c *Client) Play(ctx context.Context) error {
	return c.call(ctx, http.MethodPut, "/play", nil, nil)
}

// Pause stops the music.
func (c *Client) Pause(ctx context.Context) error {
	return c.call(ctx, http.MethodPut, "/pause", nil, nil)
}

// Next skips to the next track.
func (c *Client) Next(ctx context.Context) error {
	return c.call(ctx, http.MethodPost, "/next", nil, nil)
}

// Previous goes back one track.
func (c *Client) Previous(ctx context.Context) error {
	return c.call(ctx, http.MethodPost, "/previous", nil, nil)
}

// SetVolume changes the volume of the active speaker.
func (c *Client) SetVolume(ctx context.Context, percent int) error {
	return c.call(ctx, http.MethodPut, "/volume?volume_percent="+strconv.Itoa(percent), nil, nil)
}

// MoveTo continues the music on another speaker.
func (c *Client) MoveTo(ctx context.Context, speaker string) error {
	return c.call(ctx, http.MethodPut, "", map[string]any{"device_ids": []string{speaker}, "play": true}, nil)
}

func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	if wait := c.limited(); wait > 0 {
		return &LimitError{wait} // Spotify asked for a break
	}
	rejected := ""
	for {
		access, err := c.access(ctx, rejected)
		if err != nil {
			return err
		}
		status, err := c.request(ctx, access, method, "/v1/me/player"+path, body, out)
		if status == http.StatusUnauthorized && rejected == "" {
			rejected = access // revoked early: get a new one, once
			continue
		}
		return err
	}
}

// limited returns how long Spotify still wants no requests, in full seconds.
func (c *Client) limited() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return (c.limitedUntil.Sub(c.Now()) + time.Second - 1).Truncate(time.Second)
}

func (c *Client) request(ctx context.Context, access, method, path string, body, out any) (int, error) {
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.APIURL+path, &payload)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("spotify: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNoContent:
		return res.StatusCode, nil
	case res.StatusCode < 300:
		if out == nil {
			return res.StatusCode, nil // some commands answer with a text that is not JSON
		}
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			return res.StatusCode, fmt.Errorf("spotify: %w", err)
		}
		return res.StatusCode, nil
	case res.StatusCode == http.StatusTooManyRequests:
		wait := defaultRetry
		if seconds, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && seconds > 0 {
			wait = time.Duration(seconds) * time.Second
		}
		c.mu.Lock()
		c.limitedUntil = c.Now().Add(wait)
		c.mu.Unlock()
		return res.StatusCode, &LimitError{wait}
	}
	var problem struct {
		Error struct {
			Message string `json:"message"`
			Reason  string `json:"reason"`
		} `json:"error"`
	}
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 2000)) // the status alone is enough
	if json.Unmarshal(answer, &problem) != nil {
		problem.Error.Message = strings.TrimSpace(string(answer)) // some refusals are plain text
	}
	switch {
	case res.StatusCode == http.StatusForbidden && strings.Contains(problem.Error.Message, "registered"): // "The user is not registered for this application"
		return res.StatusCode, ErrUnknownAccount
	case problem.Error.Reason == "NO_ACTIVE_DEVICE":
		return res.StatusCode, fmt.Errorf("%w: choose a speaker first", domain.ErrConflict)
	case problem.Error.Reason == "PREMIUM_REQUIRED":
		return res.StatusCode, fmt.Errorf("%w: Spotify allows this only with Premium", domain.ErrConflict)
	case res.StatusCode == http.StatusForbidden, res.StatusCode == http.StatusNotFound:
		return res.StatusCode, fmt.Errorf("%w: Spotify refused: %s", domain.ErrConflict, problem.Error.Message)
	}
	return res.StatusCode, fmt.Errorf("%w: Spotify answered %s", domain.ErrUnavailable, res.Status)
}

// CallbackURL is the address that Spotify returns to after the sign-in.
func CallbackURL(publicURL string) string {
	address, err := url.JoinPath(publicURL, "/api/music/callback")
	if err != nil {
		return ""
	}
	return address
}
