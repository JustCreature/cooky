package app_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) say(t *testing.T, sentence string) string {
	t.Helper()
	return call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": sentence}).Text
}

func TestVoiceControlsTheTimersWithoutGemini(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", map[string]int{"fast": 503, "first": 503, "second": 503})
	if got := k.say(t, "Stop!"); got != "Nothing is cooking right now." {
		t.Errorf("without a dish = %q", got)
	}
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	for _, step := range []struct {
		say, want string
		wait      time.Duration
	}{
		{"Start the timer.", "Prep aromatics needs no timer.", 0},
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"stop", "No timer is running.", 0},
		{"Start timer", "Started: Simmer broth, 12 minutes left.", 0},
		{"How long is left?", "Simmer broth: 7 minutes 30 seconds left.", 270 * time.Second},
		{"PAUSE", "Paused: Simmer broth, 7 minutes 30 seconds left.", 0},
		{"weiter", "Step 3: Cook noodles. Boil until al dente.", time.Hour},
		{"start", "Started: Cook noodles, 3 minutes left.", 0},
		{"Stopp!", "Cook noodles is done.", 4 * time.Minute}, // the alarm is ringing
		{"next", "All steps are done. Enjoy your meal!", 0},
	} {
		k.clock.Advance(step.wait)
		if got := k.say(t, step.say); got != step.want {
			t.Errorf("%q = %q, want %q", step.say, got, step.want)
		}
	}
	for _, timer := range k.active(t).Session.Timers {
		if timer.Status != "done" {
			t.Errorf("step %d is %s", timer.StepNum, timer.Status)
		}
	}
	if code, _ := k.send(t, http.MethodPost, "/api/voice", map[string]any{"text": "tell me a joke"}); code != 503 {
		t.Errorf("a question without Gemini = %d, want 503", code)
	}
}

func TestVoiceUnderstandsEverythingElseWithGemini(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.say(t, "next")
	k.say(t, "start")

	k.remote.gemini.set(`{"heard":"gib mir zwei Minuten mehr","kind":"adjust","text":"","minutes":2,"language":"de"}`, nil)
	if got := k.say(t, "gib mir zwei Minuten mehr"); got != "Simmer broth: 14 minutes left." {
		t.Errorf("two more minutes = %q", got)
	}

	k.remote.gemini.set(`{"heard":"Zu salzig!","kind":"answer","text":"Gib etwas Wasser dazu.","minutes":0,"language":"de"}`, nil)
	sound := []byte("RIFF....WAVE")
	reply := call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"audio": sound})
	if reply != (domain.VoiceReply{Heard: "Zu salzig!", Text: "Gib etwas Wasser dazu.", Language: "de"}) {
		t.Errorf("answer = %+v", reply)
	}
	asked := k.remote.gemini.asked
	if !strings.Contains(asked, base64.StdEncoding.EncodeToString(sound)) || !strings.Contains(asked, "audio/wav") || !strings.Contains(asked, "Spicy Miso Ramen") {
		t.Errorf("Gemini did not get the recording and the recipe: %.200s", asked)
	}

	k.remote.gemini.set(`{"heard":"remind me to water the basil","kind":"task","text":"Water the basil","minutes":0,"language":"en"}`, nil)
	if got := k.say(t, "remind me to water the basil"); got != "Added to the tasks: Water the basil" {
		t.Errorf("task = %q", got)
	}
	k.remote.gemini.when("They said", `{"heard":"we need milk","kind":"shopping","text":"","minutes":0,"language":"en"}`)
	k.remote.gemini.when("Update a household", `{"bought_ids":[],"restock":[],"bought_extra":[],"stock":[],"add":[{"name":"Milk","quantity":"","category":"dairy"}]}`)
	if got := k.say(t, "we need milk"); got != "On the shopping list: Milk." {
		t.Errorf("shopping = %q", got)
	}
	if code, _ := k.send(t, http.MethodPost, "/api/voice", map[string]any{"text": " "}); code != 422 {
		t.Errorf("silence = %d, want 422", code)
	}
}
