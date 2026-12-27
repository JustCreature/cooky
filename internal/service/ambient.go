package service

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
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

// TopicBackground is published when there is another background photo.
const TopicBackground = "background"

// Ambient provides the weather and the daily background photo. Both keep working
// from their cache when the internet is down.
type Ambient struct {
	weather  *weather.Client
	photos   *photos.Client
	photoDir string
	hub      *events.Hub
	zone     *time.Location
	now      func() time.Time

	weatherMu sync.Mutex
	last      domain.Weather
	lastAt    time.Time

	photoMu       sync.Mutex
	photoFailedAt time.Time
}

// NewAmbient returns an Ambient service that caches photos in photoDir.
func NewAmbient(w *weather.Client, p *photos.Client, photoDir string, hub *events.Hub, zone *time.Location, now func() time.Time) *Ambient {
	return &Ambient{weather: w, photos: p, photoDir: photoDir, hub: hub, zone: zone, now: now}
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
	photo, err := s.current(ctx)
	if err != nil {
		return domain.Image{}, err
	}
	data, err := os.ReadFile(photo.file)
	return domain.Image{ContentType: "image/webp", Data: data, Stale: photo.day != s.today()}, err
}

// BackgroundVersion names the photo that Background returns. Another photo has another name.
func (s *Ambient) BackgroundVersion(ctx context.Context) (string, error) {
	s.photoMu.Lock()
	defer s.photoMu.Unlock()
	photo, err := s.current(ctx)
	return strings.TrimSuffix(filepath.Base(photo.file), photoType), err
}

// NextBackground replaces today's photo with another one, which stays until midnight.
func (s *Ambient) NextBackground(ctx context.Context) error {
	s.photoMu.Lock()
	defer s.photoMu.Unlock()
	photo, err := s.current(ctx)
	if err != nil {
		return err
	}
	shown, err := os.ReadFile(photo.file)
	if err != nil {
		return err
	}
	if photo.day != s.today() { // an outage has kept yesterday's
		photo.tried = 0
	}
	if err := s.download(ctx, photo.tried, shown); err != nil {
		slog.WarnContext(ctx, "no other background", "err", err)
		return fmt.Errorf("%w: another picture could not be loaded, please try again later", domain.ErrUnavailable)
	}
	return nil
}

const photoType = ".webp"

// photo is a downloaded picture. Its name has the day, and how many pictures of that day were tried until this one.
type photo struct {
	file, day string
	tried     int
}

func (s *Ambient) today() string { return s.now().In(s.zone).Format(time.DateOnly) }

// current returns the newest photo, after trying to download today's, and removes the older ones.
func (s *Ambient) current(ctx context.Context) (photo, error) {
	cached, err := s.cached()
	if err != nil {
		return photo{}, err
	}
	// While the internet is down, do not let every request wait for the timeout.
	if (len(cached) == 0 || cached[len(cached)-1].day != s.today()) && s.now().Sub(s.photoFailedAt) >= photoRetry {
		// A page that is closed too early must not count as a failed download.
		if err := s.download(context.WithoutCancel(ctx), 0, nil); err != nil {
			slog.WarnContext(ctx, "background download failed", "err", err)
			s.photoFailedAt = s.now()
		} else if cached, err = s.cached(); err != nil {
			return photo{}, err
		}
	}
	if len(cached) == 0 {
		return photo{}, fmt.Errorf("%w: no background photo", domain.ErrUnavailable)
	}
	newest := cached[len(cached)-1]
	for _, old := range cached[:len(cached)-1] {
		if err := os.Remove(old.file); err != nil {
			slog.WarnContext(ctx, "remove old background", "err", err)
		}
	}
	return newest, nil
}

// cached returns the downloaded photos, the newest one last.
func (s *Ambient) cached() ([]photo, error) {
	files, err := filepath.Glob(filepath.Join(s.photoDir, "????-??-??*"+photoType))
	photos := make([]photo, len(files))
	for i, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), photoType)
		tried, _ := strconv.Atoi(strings.TrimPrefix(name[len(time.DateOnly):], "-")) // earlier versions of the app stored only the day
		photos[i] = photo{file, name[:len(time.DateOnly)], tried}
	}
	slices.SortFunc(photos, func(a, b photo) int { return cmp.Or(cmp.Compare(a.day, b.day), cmp.Compare(a.tried, b.tried)) })
	return photos, err
}

// download stores a photo for today that is not the one that is shown now, and tells the screens.
func (s *Ambient) download(ctx context.Context, tried int, shown []byte) error {
	data, tried, err := s.pick(ctx, tried, shown)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.photoDir, 0o750); err != nil {
		return err
	}
	// Rename so that a crash cannot leave half a picture behind.
	target := filepath.Join(s.photoDir, fmt.Sprintf("%s-%03d%s", s.today(), tried, photoType))
	if err := os.WriteFile(target+".tmp", data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(target+".tmp", target); err != nil {
		return err
	}
	s.hub.Publish(TopicBackground)
	return nil
}

// pick returns the next colourful picture of today after the ones that were tried, or the most colourful one of several, and how
// many were tried then. The service has some pictures under several names, so it leaves out the one that is shown now.
func (s *Ambient) pick(ctx context.Context, tried int, shown []byte) ([]byte, int, error) {
	var best []byte
	var failure error
	most := -1.0
	for range photoTries {
		tried++
		data, err := s.photos.Fetch(ctx, fmt.Sprintf("%s-%d", s.today(), tried))
		if err != nil {
			failure = err
			break // better a pale picture than none
		}
		if bytes.Equal(data, shown) {
			continue
		}
		img, err := images.Decode(data)
		if err != nil {
			failure = err
			break
		}
		colour, light := images.Tone(img)
		if colour >= minColour && light <= maxLight {
			return data, tried, nil
		}
		if colour > most {
			best, most = data, colour
		}
	}
	if best == nil {
		return nil, tried, cmp.Or(failure, errNoOther)
	}
	return best, tried, nil
}

var errNoOther = errors.New("the picture service has only the same picture")
