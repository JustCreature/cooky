package config

import (
	"slices"
	"testing"
)

func TestListsMayContainSpaces(t *testing.T) {
	t.Setenv("GEMINI_MODELS", " first, second ,,")
	t.Setenv("GEMINI_FAST_MODELS", "fast, faster")
	t.Setenv("ALLOWED_TELEGRAM_USER_IDS", "1, 2,")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.GeminiModels, []string{"first", "second"}) {
		t.Errorf("models = %q", cfg.GeminiModels)
	}
	if !slices.Equal(cfg.GeminiFastModels, []string{"fast", "faster"}) {
		t.Errorf("fast models = %q", cfg.GeminiFastModels)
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
