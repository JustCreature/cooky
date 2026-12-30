package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/config"
)

// The command works next to a running app, so it must not touch the database.
func TestJournalCommand(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir = t.TempDir()
	if err := os.MkdirAll(cfg.JournalDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	const day = `{"time":"2026-12-24T18:42:00+01:00","kind":"heard","conversation":"a","text":"We need butter."}
{"time":"2026-12-24T19:10:00+01:00","kind":"heard","conversation":"b","text":"Did you call your mother?","private":true}
`
	if err := os.WriteFile(filepath.Join(cfg.JournalDir(), "2026-12-24.jsonl"), []byte(day), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		if err := readJournal(&out, cfg, args); err != nil {
			return "error: " + err.Error()
		}
		return out.String()
	}
	const butter, mother = "18:42:00  heard “We need butter.”\n", "19:10:00  heard “Did you call your mother?” private\n"
	for _, c := range []struct{ args, want string }{
		{"2026-12-24", "Thursday, 2026-12-24\n\n" + butter + "\n" + mother},
		{"2026-12-24 19:00", "Thursday, 2026-12-24\n\n" + mother},
		{"2026-12-24 18:00 19:00", "Thursday, 2026-12-24\n\n" + butter},
		{"", "Nothing was written down on "}, // today
		{"18:00", "Nothing was written down on "},
		{"yesterday", "error: the day must look like"},
		{"2026-12-24 1:00 2:00 3:00", "error: usage"},
		{"forget-private", "The words of 1 private events are gone."},
		{"2026-12-24 19:00", "Thursday, 2026-12-24\n\n19:10:00  heard private length=25\n"},
	} {
		if got := journal(strings.Fields(c.args)...); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q =\n%s\nwant\n%s", c.args, got, c.want)
		}
	}
	if _, err := os.Stat(cfg.DBPath()); !os.IsNotExist(err) {
		t.Errorf("there is a database now: %v", err)
	}
}
