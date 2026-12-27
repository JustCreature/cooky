package app_test

import (
	"bytes"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

type home struct{ Events, Tasks []domain.HomeItem }

func titles(items []domain.HomeItem) string {
	var names []string
	for _, item := range items {
		names = append(names, item.Title)
	}
	return strings.Join(names, ", ")
}

func TestTasks(t *testing.T) {
	k := start(t)
	add := func(title string) domain.HomeItem {
		return call[domain.HomeItem](t, k, http.MethodPost, "/api/home/items", map[string]any{"type": "task", "title": title})
	}
	eggs, broth := add("Soak eggs"), add("  Prep broth ")
	feed, stop := k.hub.Subscribe()
	defer stop()

	call[any](t, k, http.MethodPatch, "/api/home/items/2", map[string]any{"is_completed": true})
	if event := <-feed; event.Type != "home" {
		t.Errorf("published %q, want home", event.Type)
	}
	got := call[home](t, k, http.MethodGet, "/api/home", nil)
	if titles(got.Tasks) != "Soak eggs, Prep broth" || !got.Tasks[1].IsCompleted {
		t.Errorf("tasks = %+v, want open ones first", got.Tasks)
	}
	if eggs.ID == broth.ID {
		t.Error("ids are not unique")
	}

	call[any](t, k, http.MethodDelete, "/api/home/items/1", nil)
	if got := call[home](t, k, http.MethodGet, "/api/home", nil); titles(got.Tasks) != "Prep broth" {
		t.Errorf("after delete: %q", titles(got.Tasks))
	}
	if code, _ := k.send(t, http.MethodDelete, "/api/home/items/1", nil); code != 404 {
		t.Errorf("second delete = %d, want 404", code)
	}
}

func TestCalendarShowsTheLocalDay(t *testing.T) {
	k := start(t)
	for title, due := range map[string]string{
		"yesterday": "2026-12-24T22:59:00Z", // 23:59 in Berlin
		"morning":   "2026-12-25T00:15:00+01:00",
		"late":      "2026-12-25T22:59:00Z",
		"tomorrow":  "2026-12-25T23:00:00Z", // midnight in Berlin, still the 25th in UTC
	} {
		call[any](t, k, http.MethodPost, "/api/home/items", map[string]any{"type": "calendar", "title": title, "due_at": due})
	}
	if got := call[home](t, k, http.MethodGet, "/api/home", nil); titles(got.Events) != "morning, late" {
		t.Errorf("events = %q", titles(got.Events))
	}
	k.clock.Advance(6 * time.Hour)
	if got := call[home](t, k, http.MethodGet, "/api/home", nil); titles(got.Events) != "tomorrow" {
		t.Errorf("events after midnight = %q", titles(got.Events))
	}
}

const googleCalendar = `BEGIN:VCALENDAR
BEGIN:VEVENT
UID:1
DTSTART;VALUE=DATE:20261225
SUMMARY:Christmas
END:VEVENT
BEGIN:VEVENT
UID:2
DTSTART;TZID=Europe/Berlin:20261204T190000
RRULE:FREQ=WEEKLY
SUMMARY:Movie night
END:VEVENT
END:VCALENDAR
`

// The movie night is shared. It is the 25th: the train arrives today, the visit lasts until tomorrow.
const partnerCalendar = `BEGIN:VCALENDAR
BEGIN:VEVENT
UID:2
DTSTART;TZID=Europe/Berlin:20261204T190000
RRULE:FREQ=WEEKLY
SUMMARY:Movie night
END:VEVENT
BEGIN:VEVENT
UID:3
DTSTART;TZID=Europe/Berlin:20261224T220000
DTEND;TZID=Europe/Berlin:20261225T003000
SUMMARY:Night train
END:VEVENT
BEGIN:VEVENT
UID:4
DTSTART;TZID=Europe/Berlin:20261224T180000
DTEND;TZID=Europe/Berlin:20261226T100000
SUMMARY:Visit
END:VEVENT
END:VCALENDAR
`

func TestGoogleCalendarIsMixedIn(t *testing.T) {
	k := start(t)
	call[any](t, k, http.MethodPost, "/api/home/items", map[string]any{"type": "calendar", "title": "Call mum", "due_at": "2026-12-25T12:00:00Z"})
	k.remote.calendar.Store(true)
	k.runJobs(t)
	var got home
	eventually(t, "the calendar", func() bool {
		got = call[home](t, k, http.MethodGet, "/api/home", nil)
		return titles(got.Events) == "Visit, Christmas, Night train, Call mum, Movie night"
	})
	visit, christmas, train, mum, movie := got.Events[0], got.Events[1], got.Events[2], got.Events[3], got.Events[4]
	if !visit.AllDay || !christmas.AllDay || !christmas.ReadOnly || mum.ReadOnly || mum.EndsAt != nil || movie.EndsAt != nil || movie.DueAt.Format("15:04") != "18:00" {
		t.Errorf("events = %+v", got.Events)
	}
	if train.AllDay || train.EndsAt == nil || train.EndsAt.Format(time.RFC3339) != "2026-12-24T23:30:00Z" {
		t.Errorf("event that began yesterday = %+v", train)
	}
}

func TestInvalidItemsAreRejected(t *testing.T) {
	k := start(t)
	for name, body := range map[string]map[string]any{
		"blank title":        {"type": "task", "title": "   "},
		"unknown type":       {"type": "party", "title": "x"},
		"event without time": {"type": "calendar", "title": "Dinner"},
	} {
		if code, answer := k.send(t, http.MethodPost, "/api/home/items", body); code != 422 {
			t.Errorf("%s: %d %s", name, code, answer)
		}
	}
}

func TestWeatherIsCachedAndSurvivesOutages(t *testing.T) {
	k := start(t)
	k.remote.down.Store(true)
	if code, _ := k.send(t, http.MethodGet, "/api/home/weather", nil); code != 503 {
		t.Errorf("without any data = %d, want 503", code)
	}
	k.remote.down.Store(false)
	for range 3 {
		got := call[domain.Weather](t, k, http.MethodGet, "/api/home/weather", nil)
		if got.TemperatureC != 7.6 || got.Condition != "Cloudy" {
			t.Fatalf("weather = %+v", got)
		}
	}
	if n := k.remote.weather.Load(); n != 1 {
		t.Errorf("asked the weather service %d times, want 1", n)
	}

	k.remote.down.Store(true)
	k.clock.Advance(time.Hour)
	call[domain.Weather](t, k, http.MethodGet, "/api/home/weather", nil)
	k.clock.Advance(3 * time.Hour)
	if code, _ := k.send(t, http.MethodGet, "/api/home/weather", nil); code != 503 {
		t.Errorf("four hour old data = %d, want 503", code)
	}
}

// backdrop is a picture for a path. It is not WebP, but the app looks at the data and not at its name.
func backdrop(path string, colourful bool) []byte {
	sum := crc32.ChecksumIEEE([]byte(path))
	tint := color.RGBA{R: 200, G: uint8(sum), B: 20, A: 255} //nolint:gosec // any part of the sum will do
	if !colourful {
		tint = color.RGBA{R: 230, G: 230, B: 230, A: 255}
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	draw.Draw(img, img.Bounds(), image.NewUniform(tint), image.Point{}, draw.Src)
	var out bytes.Buffer
	_ = png.Encode(&out, img) // a buffer takes everything
	return out.Bytes()
}

func TestBackgroundIsColourful(t *testing.T) {
	k := start(t)
	tint := func() color.Color {
		t.Helper()
		status, data := k.send(t, http.MethodGet, "/api/home/background", nil)
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil || status != 200 {
			t.Fatalf("status = %d, err = %v", status, err)
		}
		return img.At(0, 0)
	}
	gray := func(c color.Color) bool { r, g, b, _ := c.RGBA(); return r == g && g == b }

	k.remote.pale.Store(3)
	if gray(tint()) || k.remote.pictures.Load() != 4 {
		t.Errorf("a gray picture after %d downloads, want the fourth one", k.remote.pictures.Load())
	}
	k.clock.Advance(24 * time.Hour)
	k.remote.pale.Store(1000)
	if !gray(tint()) || k.remote.pictures.Load() != 10 {
		t.Errorf("%d downloads, want a gray picture after six of them", k.remote.pictures.Load()-4)
	}
}

func TestAnotherBackground(t *testing.T) {
	k := start(t)
	show := func() (version, picture string) {
		t.Helper()
		v := call[struct{ Version string }](t, k, http.MethodGet, "/api/home/background/version", nil)
		status, data := k.send(t, http.MethodGet, "/api/home/background?version="+v.Version, nil)
		if status != 200 || v.Version == "" {
			t.Fatalf("version %q, status %d", v.Version, status)
		}
		return v.Version, string(data)
	}
	const next = "/api/home/background/next"
	version, picture := show()
	feed, stop := k.hub.Subscribe()
	defer stop()

	seen := map[string]bool{picture: true}
	for range 3 {
		before := version
		call[any](t, k, http.MethodPost, next, nil)
		if event := <-feed; event.Type != "background" {
			t.Errorf("published %q, want background", event.Type)
		}
		if version, picture = show(); version == before || seen[picture] {
			t.Errorf("version %s after %s, seen before: %t", version, before, seen[picture])
		}
		seen[picture] = true
	}
	if again, same := show(); again != version || same != picture {
		t.Error("the picture changed by itself")
	}

	k.remote.down.Store(true)
	if code, answer := k.send(t, http.MethodPost, next, nil); code != 503 || !strings.Contains(string(answer), "another picture could not be loaded") {
		t.Errorf("without a network = %d %s", code, answer)
	}
	if again, same := show(); again != version || same != picture {
		t.Error("the picture is gone after a failure")
	}
	k.remote.down.Store(false)
	k.remote.pale.Store(1000) // these all look the same
	call[any](t, k, http.MethodPost, next, nil)
	if code, _ := k.send(t, http.MethodPost, next, nil); code != 503 {
		t.Errorf("the same picture again = %d, want 503", code)
	}
	k.remote.pale.Store(0)
	k.clock.Advance(24 * time.Hour)
	if tomorrow, _ := show(); !strings.HasPrefix(tomorrow, "2026-12-26-001") {
		t.Errorf("the next day has %s", tomorrow)
	}
	if files, err := filepath.Glob(filepath.Join(k.dir, "backgrounds", "*")); err != nil || len(files) != 1 {
		t.Errorf("files = %v, %v, want only the current one", files, err)
	}
}

func TestBackgroundOfAnEarlierVersionOfTheApp(t *testing.T) {
	k := start(t)
	dir := filepath.Join(k.dir, "backgrounds")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	old := backdrop("/seed/"+today+"-1/2048/1536.webp", true) // the picture that comes first today
	if err := os.WriteFile(filepath.Join(dir, today+".webp"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, data := k.send(t, http.MethodGet, "/api/home/background", nil); !bytes.Equal(data, old) || k.remote.pictures.Load() != 0 {
		t.Errorf("%d downloads, want the picture that is there", k.remote.pictures.Load())
	}
	call[any](t, k, http.MethodPost, "/api/home/background/next", nil)
	if _, data := k.send(t, http.MethodGet, "/api/home/background", nil); bytes.Equal(data, old) {
		t.Error("the next picture is the same one")
	}
}

func TestBackgroundChangesDailyAndSurvivesOutages(t *testing.T) {
	k := start(t)
	const cached, uncached = "private, max-age=3600", "no-store"
	fetch := func(wantCache string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, k.URL+"/api/home/background", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := k.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("status = %d %s (err %v)", res.StatusCode, body, err)
		}
		if got := res.Header.Get("Cache-Control"); got != wantCache {
			t.Errorf("Cache-Control = %q, want %q", got, wantCache)
		}
		return string(body)
	}
	today := fetch(cached)
	if fetch(cached) != today || k.remote.pictures.Load() != 1 {
		t.Errorf("picture was downloaded %d times, want 1", k.remote.pictures.Load())
	}
	k.clock.Advance(24 * time.Hour)
	k.remote.down.Store(true)
	for range 3 {
		if fetch(uncached) != today {
			t.Error("an outage should keep yesterday's picture")
		}
	}
	if n := k.remote.refused.Load(); n != 1 {
		t.Errorf("tried to download %d times during the pause, want 1", n)
	}
	k.remote.down.Store(false)
	k.clock.Advance(10 * time.Minute)
	if fetch(cached) == today {
		t.Error("the new day did not bring a new picture")
	}
}
