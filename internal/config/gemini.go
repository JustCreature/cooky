package config

import (
	"embed"
	"fmt"
	"strings"
)

// plans are the lists of models for a free and for a paid key. They explain themselves, so that people can copy from them.
//
//go:embed gemini-free.env gemini-paid.env
var plans embed.FS

// Models are the Gemini models for every kind of work. The first one of a list is asked first.
type Models struct {
	Plan string // free or paid

	Strong []string // write recipes, look at videos and photos, and answer in the chat

	Spoken   []string // answer questions by voice, while somebody waits
	Fast     []string // understand short messages and read labels
	Decision []string // choose from a fixed set of answers

	Live      []string // have conversations by voice
	Listening []string // do the same while the microphone is always on. They can stay silent
	Speech    []string // write down recordings
}

// loadModels takes the lists of the plan. A list in the environment goes before it.
func loadModels() (Models, error) {
	plan := env("GEMINI_PLAN", "free")
	file, err := plans.ReadFile("gemini-" + plan + ".env")
	if err != nil {
		return Models{}, fmt.Errorf("GEMINI_PLAN must be free or paid, not %q", plan)
	}
	lists := map[string]string{}
	for line := range strings.Lines(string(file)) {
		if key, list, found := strings.Cut(line, "="); found && !strings.HasPrefix(key, "#") {
			lists[key] = list
		}
	}
	list := func(key string) []string { return parseList(env(key, lists[key])) }
	models := Models{
		Plan: plan, Strong: list("GEMINI_STRONG_MODELS"),
		Spoken: list("GEMINI_SPOKEN_MODELS"), Fast: list("GEMINI_FAST_MODELS"), Decision: list("GEMINI_DECISION_MODELS"),
		Live: list("GEMINI_LIVE_MODELS"), Listening: list("GEMINI_LISTENING_MODELS"), Speech: list("GEMINI_SPEECH_MODELS"),
	}
	if env("GEMINI_STRONG_MODELS", "") == "" && env("GEMINI_MODELS", "") != "" { // its name until December 2026
		models.Strong = list("GEMINI_MODELS")
	}
	return models, nil
}
