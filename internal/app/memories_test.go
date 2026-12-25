package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestOneMemoryADayWithoutGemini(t *testing.T) {
	k := start(t)
	k.remote.down.Store(true)
	for i := range 4 {
		k.remember(t, fmt.Sprintf("Memory %d", i), "")
	}
	shown := map[string]bool{}
	for day := range 4 {
		k.clock.Set(time.Date(2026, 12, 25+day, 23, 1, 0, 0, time.UTC)) // 00:01 in Berlin
		first := k.memoryOfTheDay(t)
		for range 5 {
			k.clock.Advance(4 * time.Hour)
			if again := k.memoryOfTheDay(t); again.ID != first.ID || again.Story != first.Text {
				t.Errorf("day %d: %+v became %+v", day, first, again)
			}
		}
		shown[first.Text] = true
	}
	if len(shown) != 4 {
		t.Errorf("shown on four days: %v", shown)
	}
}

func TestMemoryChangesAtMidnightWhileGeminiIsDown(t *testing.T) {
	k := start(t)
	k.remember(t, "We got lost in Lisbon", "")
	k.remember(t, "First flat", "")
	k.remote.down.Store(true)
	k.clock.Set(time.Date(2026, 12, 25, 22, 55, 0, 0, time.UTC)) // 23:55 in Berlin
	before := k.memoryOfTheDay(t)
	k.clock.Advance(6 * time.Minute)
	after := k.memoryOfTheDay(t)
	if after.ID == before.ID {
		t.Errorf("still yesterday's memory: %+v", after)
	}
	k.remote.down.Store(false)
	k.remote.gemini.set(`{"story":"Now with a wink"}`, nil)
	k.clock.Advance(20 * time.Minute)
	if told := k.memoryOfTheDay(t); told.ID != after.ID || told.Story != "Now with a wink" {
		t.Errorf("when Gemini is back = %+v, want a story about %q", told, after.Text)
	}
}

func TestDeletingAMemoryWhileGeminiTellsIt(t *testing.T) {
	k := start(t)
	k.remote.gemini.gate = make(chan struct{})
	k.remote.gemini.set(`{"story":"Too late"}`, nil)
	note := k.remember(t, "The goose burned", "")
	status := make(chan int)
	go func() {
		res, err := k.Client().Get(k.URL + "/api/memories/today") //nolint:noctx // ends with the server
		if err != nil {
			status <- 0
			return
		}
		_ = res.Body.Close()
		status <- res.StatusCode
	}()
	eventually(t, "the question", func() bool { return k.remote.gemini.waiting.Load() == 1 })
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/memories/%d", note.ID), nil)
	close(k.remote.gemini.gate)
	if code := <-status; code != http.StatusOK {
		t.Errorf("status = %d, want 200", code)
	}
	if m := k.memoryOfTheDay(t); m != nil {
		t.Errorf("a deleted memory is shown: %+v", m)
	}
}

func TestMemoryCommand(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/memory Our song was https://youtu.be/dQw4w9WgXcQ")
	k.remote.telegram.receive(partnerA, "/memory\nWe danced in the rain")
	var texts []string
	eventually(t, "both memories", func() bool {
		texts = nil
		for _, m := range call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) {
			texts = append(texts, m.Text)
		}
		return len(texts) == 2
	})
	slices.Sort(texts)
	if texts[0] != "Our song was https://youtu.be/dQw4w9WgXcQ" || texts[1] != "We danced in the rain" {
		t.Errorf("memories = %q", texts)
	}
	if drops := call[[]domain.MediaDrop](t, k, http.MethodGet, "/api/media", nil); len(drops) != 0 {
		t.Errorf("the link also went to the Media tab: %+v", drops)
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
		"huge.txt": "Long ago" + strings.Repeat("\n", 80_000),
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

func TestPhotoMemories(t *testing.T) {
	k := start(t)
	k.remote.gemini.when("Describe this photo", `{"text":"Two people at a market.","writing":"Fresh figs 3 EUR","date":"2019-08-04"}`)
	library := filepath.Join(k.dir, "memories", "Italy")
	if err := os.MkdirAll(library, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"2018-06-01.jpg": photo(t, ""), ".hidden.jpg": photo(t, ""), "broken.png": []byte("x")} {
		if err := os.WriteFile(filepath.Join(library, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	k.runJobs(t)
	memories := func() []domain.Memory { return call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) }
	eventually(t, "the library", func() bool { return len(memories()) == 1 })
	m := memories()[0]
	if m.EventDate != "2018-06-01" || m.Text != "Two people at a market.\nWriting on the photo: Fresh figs 3 EUR" || m.Photo == "" {
		t.Errorf("from the library = %+v", m)
	}

	added := call[domain.Memory](t, k, http.MethodPost, "/api/memories/photo", map[string]any{"photo": photo(t, "")})
	if added.EventDate != "2019-08-04" {
		t.Errorf("the date on the photo was not used: %+v", added)
	}
	k.remote.telegram.send(partnerA, map[string]any{"caption": "/memory Our first garden", "photo": []any{map[string]any{"file_id": "photo"}}})
	k.waitForMessage(t, "to 101: I will remember that.")
	if own := memories()[2]; own.Text != "Our first garden" || own.Photo == "" {
		t.Errorf("own text = %+v", own)
	}

	for _, m := range memories() {
		call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/memories/%d", m.ID), nil)
	}
	if files, _ := os.ReadDir(filepath.Join(k.dir, "uploads")); len(files) != 0 {
		t.Errorf("%d pictures are left", len(files))
	}
}
