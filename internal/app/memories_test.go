package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) remember(t *testing.T, text, date string) domain.Memory {
	t.Helper()
	body := map[string]any{"text": text}
	if date != "" {
		body["event_date"] = date
	}
	return call[domain.Memory](t, k, http.MethodPost, "/api/memories", body)
}

func (k kitchen) memoryOfTheDay(t *testing.T) *domain.DailyMemory {
	t.Helper()
	return call[struct{ Memory *domain.DailyMemory }](t, k, http.MethodGet, "/api/memories/today", nil).Memory
}

func TestMemoryOfTheDay(t *testing.T) {
	k := start(t) // it is 25 December
	if m := k.memoryOfTheDay(t); m != nil {
		t.Errorf("without memories = %+v", m)
	}
	k.remember(t, "We got lost in Lisbon", "2023-05-02")
	k.remember(t, "The goose burned", "2021-12-25")
	k.remember(t, "First flat", "")

	k.remote.gemini.set(`{"story":"Five years ago the goose burned!"}`, nil)
	first := k.memoryOfTheDay(t)
	if first == nil || first.Text != "The goose burned" || first.Story != "Five years ago the goose burned!" {
		t.Fatalf("on the anniversary = %+v", first)
	}
	k.remote.gemini.set(`{"story":"Another story"}`, nil)
	if again := k.memoryOfTheDay(t); again.Story != first.Story {
		t.Errorf("the story changed during the day: %q", again.Story)
	}
	shown := map[string]bool{first.Text: true}
	for range 2 { // every memory gets its turn before one repeats
		k.clock.Advance(24 * 60 * 60 * 1e9)
		shown[k.memoryOfTheDay(t).Text] = true
	}
	if len(shown) != 3 {
		t.Errorf("shown on three days: %v", shown)
	}
}

func TestMemoryWithoutGeminiAndAfterDeleting(t *testing.T) {
	k := start(t)
	note := k.remember(t, "We painted the kitchen", "2020-01-01")
	k.remote.down.Store(true)
	if m := k.memoryOfTheDay(t); m.Story != "We painted the kitchen" {
		t.Errorf("without Gemini = %+v, want the note itself", m)
	}
	k.remote.down.Store(false)
	k.remote.gemini.set(`{"story":"Paint everywhere!"}`, nil)
	k.clock.Advance(20 * 60 * 1e9)
	if m := k.memoryOfTheDay(t); m.Story != "Paint everywhere!" {
		t.Errorf("when Gemini is back = %+v", m)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/memories/%d", note.ID), nil)
	if m := k.memoryOfTheDay(t); m != nil {
		t.Errorf("a deleted memory is still shown: %+v", m)
	}
}

func TestMemoriesFromFilesAndTelegram(t *testing.T) {
	k := start(t)
	dir := filepath.Join(k.dir, "memories")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"2024-07-31 beach.txt": "Sand in the pasta\n", "undated.md": "We adopted a cactus", "empty.txt": " ", "photo.jpg": "x", "2024-99-99.txt": "bad date",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/memory We danced in the rain")
	k.waitForMessage(t, "to 101: I will remember that.")
	var got []string
	eventually(t, "the import", func() bool {
		got = nil
		for _, m := range call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) {
			got = append(got, strings.TrimSpace(m.EventDate+" "+m.Text))
		}
		return len(got) == 3
	})
	if got[0] != "2024-07-31 Sand in the pasta" {
		t.Errorf("memories = %q", got)
	}
}
