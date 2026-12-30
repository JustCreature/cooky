package journal_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/journal"
)

// Forgetting is another program, which must not lose what the app writes at the same moment.
func TestForgettingWhileTheAppWrites(t *testing.T) {
	const writers, each = 4, 25
	app := &journal.Journal{Dir: t.TempDir(), Zone: time.UTC, Now: time.Now, Private: true}
	program := &journal.Journal{Dir: app.Dir, Zone: time.UTC, Now: time.Now, Private: true}
	var writing sync.WaitGroup
	for range writers {
		writing.Go(func() {
			ctx := journal.WithRequest(app.Into(t.Context()), journal.Kitchen)
			for i := range each {
				journal.Write(ctx, journal.Heard, "text", "Did you call your mother?", "private", true)
				journal.Write(ctx, journal.Heard, "text", fmt.Sprint("We need butter ", i))
			}
		})
	}
	done := make(chan struct{})
	go func() {
		writing.Wait()
		close(done)
	}()
	total, last := 0, false
	for !last {
		select {
		case <-done:
			last = true
		default:
		}
		count, err := program.ForgetPrivate()
		if err != nil {
			t.Fatal(err)
		}
		total += count
	}
	files, _ := filepath.Glob(filepath.Join(app.Dir, "*"))
	var all string
	for _, name := range files { // two around midnight
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all += string(raw)
	}
	if total != writers*each || strings.Count(all, "butter") != writers*each || strings.Count(all, `"private":true,"length":25}`) != writers*each || strings.Contains(all, "mother") {
		t.Errorf("%d forgotten, %d others, %d lines, want %d of each", total, strings.Count(all, "butter"), strings.Count(all, "\n"), writers*each)
	}
}

func TestTheTimelineOfAnEvening(t *testing.T) {
	now := time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)
	book := &journal.Journal{Dir: t.TempDir(), Zone: time.FixedZone("Berlin", 3600), Now: func() time.Time { return now }}
	for _, sentence := range []string{"I had tea", "I had soup", "I had cake"} { // at 18:00, 20:30 and 23:00
		ctx := journal.WithRequest(book.Into(t.Context()), journal.Kitchen)
		journal.Write(ctx, journal.Message, "text", sentence)
		now = now.Add(90 * time.Minute)
		journal.Write(ctx, journal.Reply, "text", strings.Repeat("Very well. ", 100), "ms", 90)
		now = now.Add(time.Hour)
	}
	show := func(day, from, to string) string {
		t.Helper()
		var out strings.Builder
		if err := book.Print(&out, day, from, to); err != nil {
			return err.Error()
		}
		return out.String()
	}
	for name, c := range map[string]struct{ day, from, to, want, not string }{
		"all of it":    {"2026-12-30", "", "", "18:00:00  message “I had tea” request=", "soup and cake"},
		"the evening":  {"2026-12-30", "20:00", "21:59", "soup", "cake"},
		"its end":      {"2026-12-30", "22:30", "", "cake", "tea"},
		"with a step":  {"2026-12-30", "19:00", "20:00", "tea", "soup"}, // it began before that
		"another day":  {"2026-12-29", "", "", "Nothing was written down on 2026-12-29", "tea"},
		"after dinner": {"2026-12-31", "", "", "00:30:00  reply", "cake"},
		"no day":       {"30.12.", "", "", "must look like 2026-12-30", "tea"},
		"no time":      {"2026-12-30", "8 pm", "", "must look like 18:30", "tea"},
	} {
		if got := show(c.day, c.from, c.to); !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%s =\n%s", name, got)
		}
	}
}
