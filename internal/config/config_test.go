package config

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestListsMayContainSpaces(t *testing.T) {
	t.Setenv("GEMINI_STRONG_MODELS", " first, second ,,")
	t.Setenv("GEMINI_FAST_MODELS", "fast, faster")
	t.Setenv("ALLOWED_TELEGRAM_USER_IDS", "1, 2,")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Gemini.Strong, []string{"first", "second"}) {
		t.Errorf("models = %q", cfg.Gemini.Strong)
	}
	if !slices.Equal(cfg.Gemini.Fast, []string{"fast", "faster"}) {
		t.Errorf("fast models = %q", cfg.Gemini.Fast)
	}
	if !slices.Equal(cfg.TelegramUserIDs, []int64{1, 2}) {
		t.Errorf("user ids = %d", cfg.TelegramUserIDs)
	}
}

func TestBlankSettingsAreLikeMissingOnes(t *testing.T) {
	for value, want := range map[string]string{"": "Germany", "  ": "Germany", " Austria ": "Austria"} {
		t.Setenv("COUNTRY", value)
		if cfg, err := Load(); err != nil || cfg.Country != want {
			t.Errorf("%q became %q, want %q (%v)", value, cfg.Country, want, err)
		}
	}
}

func TestBothPlansNameModelsForEverything(t *testing.T) {
	for plan, spoken := range map[string]string{"": "gemini-3-flash-preview", "free": "gemini-3-flash-preview", "paid": "gemini-helium"} {
		t.Setenv("GEMINI_PLAN", plan)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Gemini; got.Strong[0] != "gemini-helium" || got.Spoken[0] != spoken {
			t.Errorf("%q asks %s first, and %s by voice", plan, got.Strong[0], got.Spoken[0])
		}
		lists := reflect.ValueOf(cfg.Gemini)
		for i := range lists.NumField() {
			list, ok := lists.Field(i).Interface().([]string)
			if !ok {
				continue // the name of the plan
			}
			if unique := slices.Compact(slices.Sorted(slices.Values(list))); len(list) == 0 || len(unique) != len(list) {
				t.Errorf("%q has %q for %s", plan, list, lists.Type().Field(i).Name)
			}
		}
	}
	t.Setenv("GEMINI_PLAN", "gold")
	if _, err := Load(); err == nil {
		t.Error("an unknown plan was accepted")
	}
}

func TestOwnModelsGoBeforeThePlan(t *testing.T) {
	t.Setenv("GEMINI_PLAN", "paid")
	t.Setenv("GEMINI_SPOKEN_MODELS", "mine")
	t.Setenv("GEMINI_MODELS", "old")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Gemini; got.Spoken[0] != "mine" || got.Strong[0] != "old" || got.Fast[0] != "gemini-3.5-flash-lite" {
		t.Errorf("models = %+v", got)
	}
	t.Setenv("GEMINI_STRONG_MODELS", "new")
	if cfg, err = Load(); err != nil || cfg.Gemini.Strong[0] != "new" {
		t.Errorf("models = %+v (%v), want the new name before the old one", cfg.Gemini, err)
	}
}

// People copy the lists from there.
func TestTheExampleShowsTheModelsOfBothPlans(t *testing.T) {
	example, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range []string{"free", "paid"} {
		file, err := plans.ReadFile("gemini-" + plan + ".env")
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(file)) {
			if strings.HasPrefix(line, "GEMINI_") && !strings.Contains(string(example), "\n# "+line) {
				t.Errorf(".env.example does not have this list of the %s plan: %s", plan, line)
			}
		}
	}
}

func TestSettingsOfTheJournal(t *testing.T) {
	for _, c := range []struct {
		days, private string
		wantDays      int
		wantPrivate   bool
		fails         bool
	}{{"", "", 90, true, false}, {"0", "false", 0, false, false}, {"a week", "", 0, false, true}, {"-1", "", 0, false, true}, {"", "maybe", 0, false, true}} {
		t.Setenv("JOURNAL_DAYS", c.days)
		t.Setenv("JOURNAL_PRIVATE", c.private)
		if cfg, err := Load(); cfg.JournalDays != c.wantDays || cfg.JournalPrivate != c.wantPrivate || (err != nil) != c.fails {
			t.Errorf("%q and %q became %d and %v (%v)", c.days, c.private, cfg.JournalDays, cfg.JournalPrivate, err)
		}
	}
}
