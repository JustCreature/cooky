package app_test

import (
	"encoding/base64"
	"fmt"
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

// conversation says one sentence after another and checks the answers.
func (k kitchen) conversation(t *testing.T, language string, lines []voiceLine) {
	t.Helper()
	for _, line := range lines {
		k.clock.Advance(line.wait)
		got := call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": line.say})
		if got.Text != line.want || got.Language != language {
			t.Errorf("%q = %q (%s), want %q (%s)", line.say, got.Text, got.Language, line.want, language)
		}
	}
}

type voiceLine struct {
	say, want string
	wait      time.Duration // before it is said
}

func TestVoiceControlsTheTimersWithoutGemini(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(503))
	if got := k.say(t, "Stop!"); got != "Nothing is cooking right now." {
		t.Errorf("without a dish = %q", got)
	}
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.conversation(t, "en", []voiceLine{
		{"Start the timer.", "Prep aromatics needs no timer.", 0},
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"stop", "No timer is running.", 0},
		{"Start timer", "Started: Simmer broth, 12 minutes left.", 0},
		{"How long is left?", "Simmer broth: 7 minutes 30 seconds left.", 270 * time.Second},
		{"PAUSE", "Paused: Simmer broth, 7 minutes 30 seconds left.", 0},
		{"done", "Step 3: Cook noodles. Boil until al dente.", time.Hour},
		{"start", "Started: Cook noodles, 3 minutes left.", 0},
		{"Stop!", "Cook noodles is done.", 4 * time.Minute}, // the alarm is ringing
		{"next", "All steps are done. Enjoy your meal!", 0},
	})
	for _, timer := range k.active(t).Session.Timers {
		if timer.Status != "done" {
			t.Errorf("step %d is %s", timer.StepNum, timer.Status)
		}
	}
	if code, _ := k.send(t, http.MethodPost, "/api/voice", map[string]any{"text": "tell me a joke"}); code != 503 {
		t.Errorf("a question without Gemini = %d, want 503", code)
	}
}

// The language of the kitchen decides, and not the one that somebody speaks.
func TestVoiceAnswersInTheLanguageOfTheKitchen(t *testing.T) {
	k := start(t)
	k.conversation(t, "en", []voiceLine{{"Weiter!", "Nothing is cooking right now.", 0}})
	k.speak(t, "ru")
	k.conversation(t, "en", []voiceLine{{"Weiter!", "Nothing is cooking right now.", 0}}) // there are no Russian ones, and no voice should read English as Russian
	k.speak(t, "de")
	k.conversation(t, "de", []voiceLine{{"Next!", "Gerade wird nichts gekocht.", 0}})
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.conversation(t, "de", []voiceLine{
		{"Timer starten", "Prep aromatics braucht keinen Timer.", 0},
		{"Nächster Schritt", "Schritt 2: Simmer broth. Add stock and miso.", 0},
		{"wie lange noch", "Simmer broth läuft noch nicht.", 0},
		{"starte den Timer", "Gestartet: Simmer broth, noch 12 Minuten.", 0},
		{"Wie lange noch?", "Simmer broth: noch 1 Minute 1 Sekunde.", 659 * time.Second},
		{"weiter", "Simmer broth läuft weiter. Schritt 3: Cook noodles. Boil until al dente.", 0},
		{"Stopp", "Simmer broth ist fertig.", 2 * time.Minute},
		{"fertig", "Das war der letzte Schritt. Guten Appetit!", 0},
		{"nochmal", "Alle Schritte sind fertig. Guten Appetit!", 0},
	})
	k.remote.gemini.when("They said", `{"heard":"Die Milch ist alle","kind":"shopping","text":"","minutes":0}`)
	k.remote.gemini.when("Update a household", `{"bought_ids":[],"restock":[],"bought_extra":[],"add":[],"stock":[{"id":1,"level":"out"}]}`)
	k.addProduct(t, product("Milch", "have"))
	k.conversation(t, "de", []voiceLine{{"Die Milch ist alle", "Kühlschrank: Milch: leer.", 0}})
}

// The broth simmers in the background while people do something else.
func TestNextStepKeepsOtherTimersRunning(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.timer(t, 2, "start", 0) // on the screen, before the first step is done
	k.conversation(t, "en", []voiceLine{
		{"repeat", "Step 1: Prep aromatics. Mince garlic and ginger.", 0},
		{"next step", "Step 3: Cook noodles. Boil until al dente.", 0},
		{"how long is left", "Simmer broth: 11 minutes left.", time.Minute},
		{"start", "Started: Cook noodles, 3 minutes left.", 0},
		{"next", "Cook noodles: 2 minutes left.", time.Minute}, // there is nothing else to do
		{"pause", "Paused: Cook noodles, 2 minutes left.", 0},  // the most urgent one
		{"resume", "Started: Cook noodles, 2 minutes left.", 0},
		{"next", "Simmer broth: 7 minutes left.", 3 * time.Minute}, // the noodles are ready
		{"next", "Simmer broth: 6 minutes left.", time.Minute},
		{"next", "That was the last step. Enjoy your meal!", 6 * time.Minute},
	})
}

func TestVoiceAdjustsTimers(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	adjust := func(minutes int) {
		k.remote.gemini.set(fmt.Sprintf(`{"heard":"","kind":"adjust","text":"","minutes":%d,"language":"en"}`, minutes), nil)
	}
	adjust(2)
	k.conversation(t, "en", []voiceLine{
		{"add two minutes", "Prep aromatics needs no timer.", 0},
		{"next", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"start", "Started: Simmer broth, 12 minutes left.", 0},
		{"two more minutes", "Simmer broth: 2 minutes left.", 14 * time.Minute}, // from now, not from the end of the timer
	})
	adjust(-5)
	k.conversation(t, "en", []voiceLine{
		{"five minutes less", "Simmer broth: time is up.", 0},
		{"next", "Step 3: Cook noodles. Boil until al dente.", 0},
		{"five minutes less", "Cook noodles: 1 minute left.", 0}, // a timer that has not started keeps a minute
	})
	if left := k.active(t).Session.Timers[2].Remaining(k.clock.Now()); left != 60 {
		t.Errorf("the timer has %d seconds, want what was announced", left)
	}
}

func TestVoiceUnderstandsEverythingElseWithGemini(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.say(t, "next")
	k.say(t, "start")

	k.remote.gemini.set(`{"heard":"gib mir zwei Minuten mehr","kind":"adjust","text":"","minutes":2}`, nil)
	if got := k.say(t, "gib mir zwei Minuten mehr"); got != "Simmer broth: 14 minutes left." {
		t.Errorf("two more minutes = %q", got)
	}

	k.remote.gemini.set(`{"heard":"Zu salzig!","kind":"answer","text":"Add some water.","minutes":0}`, nil)
	sound := []byte("RIFF....WAVE")
	reply := call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"audio": sound})
	if reply != (domain.VoiceReply{Heard: "Zu salzig!", Text: "Add some water.", Language: "en"}) {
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
	k.remote.gemini.set(`{"heard":"remind me","kind":"task","text":" ","minutes":0,"language":"en"}`, nil)
	if got := k.say(t, "remind me"); !strings.HasPrefix(got, "What should I remember?") {
		t.Errorf("task without a text = %q", got)
	}
	k.remote.gemini.set(`{"heard":"poi?","kind":"next","text":"","minutes":0}`, nil)
	k.clock.Advance(time.Hour)
	k.speak(t, "it")
	k.conversation(t, "it", []voiceLine{{"poi?", "Step 3: Cook noodles. Boil until al dente.", 0}}) // recipes are read with the voice of their language
	k.speak(t, "en")
	k.remote.gemini.when("They said", `{"heard":"we need milk","kind":"shopping","text":"","minutes":0,"language":"en"}`)
	k.remote.gemini.when("Update a household", `{"bought_ids":[],"restock":[],"bought_extra":[],"stock":[],"add":[{"name":"Milk","quantity":"","category":"dairy"}]}`)
	if got := k.say(t, "we need milk"); got != "On the shopping list: Milk." {
		t.Errorf("shopping = %q", got)
	}
	if code, _ := k.send(t, http.MethodPost, "/api/voice", map[string]any{"text": " "}); code != 422 {
		t.Errorf("silence = %d, want 422", code)
	}
}

func TestVoiceRefusesOtherRecordings(t *testing.T) {
	k := start(t)
	for name, test := range map[string]struct {
		audio []byte
		want  int
	}{
		"MP3":            {[]byte("ID3 this is not a WAV file"), 422},
		"15 seconds":     {append([]byte("RIFF....WAVE"), make([]byte, 480_000)...), 200},
		"over a minute":  {append([]byte("RIFF....WAVE"), make([]byte, 2_000_000)...), 413},
		"only a snippet": {[]byte("RIFF"), 422},
	} {
		k.remote.gemini.set(`{"heard":"","kind":"nothing","text":"","minutes":0,"language":"en"}`, nil)
		if code, body := k.send(t, http.MethodPost, "/api/voice", map[string]any{"audio": test.audio}); code != test.want {
			t.Errorf("%s = %d %.200s, want %d", name, code, body, test.want)
		}
	}
}
