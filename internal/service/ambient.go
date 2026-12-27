package service

import (
	"context"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/photos"
	"github.com/JustCreature/cooky/internal/weather"
)

const (
	weatherFresh = 15 * time.Minute
	weatherStale = 3 * time.Hour
	photoRetry   = 10 * time.Minute

	// About a quarter of the pictures are black and white, murky or nearly white. Text on them is hard to read, and they are no joy.
	photoTries = 6
	minColour  = 0.07
	maxLight   = 0.75
)

// Ambient provides the weather and the daily background photo. Both keep working
// from their cache when the internet is down.
type Ambient struct {
	weather  *weather.Client
	photos   *photos.Client
	photoDir string
	zone     *time.Location
	now      func() time.Time

	weatherMu sync.Mutex
	last      domain.Weather
	lastAt    time.Time

	photoMu       sync.Mutex
	photoFailedAt time.Time
}

// NewAmbient returns an Ambient service that caches photos in photoDir.
func NewAmbient(w *weather.Client, p *photos.Client, photoDir string, zone *time.Location, now func() time.Time) *Ambient {
	return &Ambient{weather: w, photos: p, photoDir: photoDir, zone: zone, now: now}
}

// Weather returns the current weather, at most a few hours old.
func (s *Ambient) Weather(ctx context.Context) (domain.Weather, error) {
	s.weatherMu.Lock()
	defer s.weatherMu.Unlock()
	age := s.now().Sub(s.lastAt)
	if age < weatherFresh {
		return s.last, nil
	}
	current, err := s.weather.Current(ctx)
	if err == nil {
		s.last, s.lastAt = current, s.now()
		return current, nil
	}
	slog.WarnContext(ctx, "weather lookup failed", "err", err)
	if age < weatherStale {
		return s.last, nil
	}
	return domain.Weather{}, fmt.Errorf("%w: no weather data", domain.ErrUnavailable)
}

// Background returns today's photo, or the previous one if today's cannot be downloaded.
func (s *Ambient) Background(ctx context.Context) (domain.Image, error) {
	s.photoMu.Lock()
	defer s.photoMu.Unlock()
	today := filepath.Join(s.photoDir, s.now().In(s.zone).Format(time.DateOnly)+".webp")
	// While the internet is down, do not let every request wait for the timeout.
	if _, err := os.Stat(today); err != nil && s.now().Sub(s.photoFailedAt) >= photoRetry {
		// A page that is closed too early must not count as a failed download.
		if err := s.download(context.WithoutCancel(ctx), today); err != nil {
			slog.WarnContext(ctx, "background download failed", "err", err)
			s.photoFailedAt = s.now()
		}
	}
	files, err := s.cached()
	if err != nil {
		return domain.Image{}, err
	}
	if len(files) == 0 {
		return domain.Image{}, fmt.Errorf("%w: no background photo", domain.ErrUnavailable)
	}
	newest := files[len(files)-1]
	for _, old := range files[:len(files)-1] {
		if err := os.Remove(old); err != nil {
			slog.WarnContext(ctx, "remove old background", "err", err)
		}
	}
	data, err := os.ReadFile(newest) //nolint:gosec // the path comes from our own directory listing
	return domain.Image{ContentType: "image/webp", Data: data, Stale: newest != today}, err
}

func (s *Ambient) download(ctx context.Context, target string) error {
	data, err := s.pick(ctx, strings.TrimSuffix(filepath.Base(target), ".webp"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.photoDir, 0o750); err != nil {
		return err
	}
	// Rename so that a crash cannot leave half a picture behind.
	if err := os.WriteFile(target+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(target+".tmp", target)
}

// pick returns the first colourful picture for a day, or the most colourful one of several.
func (s *Ambient) pick(ctx context.Context, day string) ([]byte, error) {
	var best []byte
	most := -1.0
	for try := range photoTries {
		data, err := s.photos.Fetch(ctx, fmt.Sprintf("%s-%d", day, try+1))
		if err == nil {
			var img image.Image
			if img, err = images.Decode(data); err == nil {
				colour, light := images.Tone(img)
				if colour >= minColour && light <= maxLight {
					return data, nil
				}
				if colour > most {
					best, most = data, colour
				}
			}
		}
		if err != nil && best == nil {
			return nil, err
		}
		if err != nil {
			break // better a pale picture than none
		}
	}
	return best, nil
}

func (s *Ambient) cached() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(s.photoDir, "????-??-??.webp"))
	slices.Sort(files)
	return files, err
}
