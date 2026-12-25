package config

import (
	"slices"
	"testing"
)

func TestModelsMayBeSeparatedBySpaces(t *testing.T) {
	t.Setenv("GEMINI_MODELS", " first, second ,,")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.GeminiModels, []string{"first", "second"}) {
		t.Errorf("models = %q", cfg.GeminiModels)
	}
}
