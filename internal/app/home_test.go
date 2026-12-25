package app_test

import (
	"net/http"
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

func TestBackgroundChangesDailyAndSurvivesOutages(t *testing.T) {
	k := start(t)
	fetch := func() string {
		t.Helper()
		code, body := k.send(t, http.MethodGet, "/api/home/background", nil)
		if code != 200 {
			t.Fatalf("status = %d %s", code, body)
		}
		return string(body)
	}
	today := fetch()
	if fetch() != today || k.remote.pictures.Load() != 1 {
		t.Errorf("picture was downloaded %d times, want 1", k.remote.pictures.Load())
	}
	k.clock.Advance(24 * time.Hour)
	k.remote.down.Store(true)
	if fetch() != today {
		t.Error("an outage should keep yesterday's picture")
	}
	k.remote.down.Store(false)
	if fetch() == today {
		t.Error("the new day did not bring a new picture")
	}
}
