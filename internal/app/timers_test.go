package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

type kitchenTimers struct {
	Timers []domain.KitchenTimer `json:"timers"`
	Now    time.Time             `json:"now"`
}

func (k kitchen) startTimer(t *testing.T, name string, seconds int) domain.KitchenTimer {
	t.Helper()
	body := map[string]any{"name": name}
	if seconds > 0 {
		body["seconds"] = seconds
	}
	return call[domain.KitchenTimer](t, k, http.MethodPost, "/api/timers", body)
}

func (k kitchen) changeTimer(t *testing.T, id int64, change map[string]any) {
	t.Helper()
	call[domain.KitchenTimer](t, k, http.MethodPatch, fmt.Sprintf("/api/timers/%d", id), change)
}

// expectTimers compares what the screen shows: "Eggs 120" for a countdown, with negative overtime, and "Dough ↑300" for a stopwatch.
func (k kitchen) expectTimers(t *testing.T, when, want string) {
	t.Helper()
	list := call[kitchenTimers](t, k, http.MethodGet, "/api/timers", nil)
	var shown []string
	for _, timer := range list.Timers {
		mark := "↑"
		if timer.EndsAt != nil {
			mark = ""
		}
		shown = append(shown, fmt.Sprintf("%s %s%d", timer.Name, mark, timer.Seconds))
	}
	if got := strings.Join(shown, ", "); got != want {
		t.Errorf("%s = %q, want %q", when, got, want)
	}
}

func TestTimersWithoutARecipe(t *testing.T) {
	k := start(t)
	k.expectTimers(t, "at first", "")
	eggs, dough := k.startTimer(t, "  Eggs ", 120), k.startTimer(t, "Dough", 0)
	k.startTimer(t, "eggs", 300) // everybody can say which one they mean
	k.startTimer(t, "", 60)
	k.startTimer(t, "", 0)
	k.expectTimers(t, "started", "Eggs 120, Dough ↑0, Eggs 2 300, Timer 60, Stopwatch ↑0")

	k.clock.Advance(150 * time.Second)
	k.expectTimers(t, "after the end, they go on", "Eggs -30, Dough ↑150, Eggs 2 150, Timer -90, Stopwatch ↑150")
	k.changeTimer(t, eggs.ID, map[string]any{"add_seconds": 60})
	k.changeTimer(t, dough.ID, map[string]any{"stop": true, "name": "Bread"})
	k.clock.Advance(20 * time.Second)
	k.expectTimers(t, "more time counts from now", "Eggs 40, Bread ↑150, Eggs 2 130, Timer -110, Stopwatch ↑170")
	k.changeTimer(t, eggs.ID, map[string]any{"add_seconds": -3600})
	k.expectTimers(t, "less time ends it", "Eggs 0, Bread ↑150, Eggs 2 130, Timer -110, Stopwatch ↑170")

	path := fmt.Sprintf("/api/timers/%d", eggs.ID)
	if code, _ := k.send(t, http.MethodDelete, path, nil); code != http.StatusNoContent {
		t.Errorf("remove = %d", code)
	}
	k.expectTimers(t, "removed", "Bread ↑150, Eggs 2 130, Timer -110, Stopwatch ↑170")
	for name, c := range map[string]struct {
		method, path string
		body         map[string]any
		want         int
	}{
		"no length":              {http.MethodPost, "/api/timers", map[string]any{"seconds": 0}, 422},
		"two days":               {http.MethodPost, "/api/timers", map[string]any{"seconds": 172_800}, 422},
		"a stopwatch has no end": {http.MethodPatch, fmt.Sprintf("/api/timers/%d", dough.ID), map[string]any{"add_seconds": 60}, 422},
		"somebody was faster":    {http.MethodDelete, path, nil, 404},
		"changed too late":       {http.MethodPatch, path, map[string]any{"add_seconds": 60}, 404},
	} {
		if code, answer := k.send(t, c.method, c.path, c.body); code != c.want {
			t.Errorf("%s: status %d, want %d: %s", name, code, c.want, answer)
		}
	}
	for n := range 16 {
		k.startTimer(t, fmt.Sprintf("Pot %d", n), 60)
	}
	if code, _ := k.send(t, http.MethodPost, "/api/timers", map[string]any{}); code != 409 {
		t.Errorf("one too many = %d, want 409", code)
	}
}

func TestATimerWithoutARecipeSendsOneAlert(t *testing.T) {
	const alert = "to 101: ⏰ Eggs: time is up!"
	k := start(t)
	eggs := k.startTimer(t, "Eggs", 120)
	k.startTimer(t, "Dough", 0)
	k.runJobs(t)
	k.clock.Advance(2 * time.Minute)
	k.waitForMessage(t, alert)
	k.changeTimer(t, eggs.ID, map[string]any{"add_seconds": 60}) // more time means a second alert, but only one
	k.clock.Advance(time.Minute)
	eventually(t, "second alert", func() bool { return strings.Count(k.remote.telegram.messages(), alert) == 2 })
	time.Sleep(1200 * time.Millisecond) // one check of the timers
	if sent := k.remote.telegram.messages(); strings.Count(sent, "to 101") != 2 {
		t.Errorf("sent %s", sent)
	}
}

// hears makes Gemini understand a sentence as a command about a timer.
func (k kitchen) hears(sentence, kind, timer string, minutes, seconds int) {
	k.remote.gemini.when("They said: "+sentence, fmt.Sprintf(`{"heard":%q,"kind":%q,"text":"","timer":%q,"minutes":%d,"seconds":%d}`,
		sentence, kind, timer, minutes, seconds))
}

func TestVoiceStartsAndStopsTimers(t *testing.T) {
	k := start(t)
	k.hears("Ten minutes for the eggs", "timer", "Eggs", 10, 0)
	k.hears("Ninety seconds", "timer", "", 1, 30)
	k.hears("Set a timer", "timer", "", 0, 0)
	k.hears("Time the dough", "stopwatch", "dough", 0, 0)
	k.hears("How long do the eggs need?", "left", "the eggs", 0, 0)
	k.hears("Two more minutes", "adjust", "", 2, 0)
	k.hears("The eggs need two more minutes", "adjust", "eggs", 2, 0)
	k.hears("A minute more for the dough", "adjust", "Dough", 1, 0)
	k.hears("Stop the dough", "stop", "Dough", 0, 0)
	k.hears("Cancel the eggs", "stop", "Eggs", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"start the timer", "How long should the timer run?", 0},
		{"Set a timer", "How long should the timer run?", 0},
		{"Ten minutes for the eggs", "Started: Eggs, 10 minutes left.", 0},
		{"how long is left", "Eggs: 9 minutes left.", time.Minute}, // there is only one
		{"Two more minutes", "Eggs: 11 minutes left.", 0},
		{"Ninety seconds", "Started: Timer, 1 minute 30 seconds left.", 0},
		{"Time the dough", "Started: Dough. It counts until you stop it.", 0},
		{"Two more minutes", "Which one: Eggs, Timer, Dough?", 0},
		{"The eggs need two more minutes", "Eggs: 13 minutes left.", 0},
		{"A minute more for the dough", "Dough counts up, so it has no end.", 0},
		{"how long is left", "Eggs: 12 minutes left. Timer: 30 seconds left. Dough: 1 minute.", time.Minute},
		{"stop", "Timer is done.", time.Minute}, // the one that is over
		{"How long do the eggs need?", "Eggs: 11 minutes left.", 0},
		{"Stop the dough", "Dough: 2 minutes.", 0},
		{"Stop the dough", "Dough is done.", time.Minute}, // everybody has read the time
		{"Cancel the eggs", "Stopped: Eggs, 10 minutes left.", 0},
		{"stop", "Nothing is cooking right now.", 0},
	})
	k.expectTimers(t, "at the end", "")
	if asked := k.remote.gemini.askedAbout("They said: Stop the dough"); !strings.Contains(asked, `Stopwatch \"Dough\", not of the recipe: 2 minutes so far`) {
		t.Error("Gemini does not know which timers there are")
	}
	k.speak(t, "de")
	k.hears("Drei Minuten für den Tee", "timer", "Tee", 3, 0)
	k.conversation(t, "de", []voiceLine{
		{"Drei Minuten für den Tee", "Gestartet: Tee, noch 3 Minuten.", 0},
		{"wie lange noch", "Tee: noch 1 Minute 10 Sekunden.", 110 * time.Second},
		{"stopp", "Tee ist fertig.", 2 * time.Minute},
	})
}

// The broth of the recipe and the eggs on the side both have a timer.
func TestVoiceTellsTimersAndStepsApart(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.hears("Five minutes for the eggs", "timer", "Eggs", 5, 0)
	k.hears("More time for the broth", "adjust", "broth", 1, 30)
	k.hears("A minute more", "adjust", "", 1, 0)
	k.conversation(t, "en", []voiceLine{
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"Five minutes for the eggs", "Started: Eggs, 5 minutes left.", 0},
		{"start", "Started: Simmer broth, 12 minutes left.", 0},
		{"stop", "Which one: Eggs, Simmer broth?", 0},
		{"More time for the broth", "Simmer broth: 13 minutes left.", 0},
		{"how long", "Eggs: 4 minutes left. Simmer broth: 12 minutes left.", time.Minute},
		{"A minute more", "Eggs: 1 minute left.", 5 * time.Minute}, // they are over
		{"stop", "Eggs is done.", 90 * time.Second},
		{"stop", "Simmer broth is done.", 10 * time.Minute},
	})
}

// People say which one they mean, and another one must not end instead.
func TestVoiceNeverTakesAnotherTimerThanTheOneThatWasSaid(t *testing.T) {
	k := start(t)
	k.hears("One minute for the boiled eggs", "timer", "Boiled eggs", 1, 0)
	k.hears("Nine minutes for the fried eggs", "timer", "Fried eggs", 9, 0)
	k.hears("Stop the potatoes", "stop", "potatoes", 0, 0)
	k.hears("Two more minutes for the pasta", "adjust", "pasta", 2, 0)
	k.hears("Two more minutes for the eggs", "adjust", "eggs", 2, 0)
	k.hears("Stop the timer", "stop", "Timer", 0, 0)
	k.hears("Stop the eggs", "stop", "eggs", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"One minute for the boiled eggs", "Started: Boiled eggs, 1 minute left.", 0},
		{"Stop the potatoes", "Which one: Boiled eggs?", 0},
		{"Nine minutes for the fried eggs", "Started: Fried eggs, 9 minutes left.", 0},
		{"Stop the potatoes", "Which one: Boiled eggs, Fried eggs?", 2 * time.Minute}, // although one of them is over
		{"Two more minutes for the pasta", "Which one: Boiled eggs, Fried eggs?", 0},
		{"Two more minutes for the eggs", "Which one: Boiled eggs, Fried eggs?", 0},
		{"Stop the timer", "Boiled eggs is done.", 0}, // that is no name
		{"One minute for the boiled eggs", "Started: Boiled eggs, 1 minute left.", 0},
		{"Stop the eggs", "Fried eggs is done. Boiled eggs is done.", 10 * time.Minute},
	})
	k.expectTimers(t, "at the end", "")
}

func TestVoiceTakesTheStepThatWasSaid(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.hears("Stop the noodles", "stop", "noodles", 0, 0)
	k.hears("How long do the noodles need", "left", "noodles", 0, 0)
	k.hears("Start the noodles", "start", "noodles", 0, 0)
	k.hears("Stop the broth", "stop", "broth", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"start", "Started: Simmer broth, 12 minutes left.", 0},
		{"Stop the noodles", "Cook noodles has not started yet.", 0},
		{"How long do the noodles need", "Cook noodles has not started yet.", 0},
		{"Start the noodles", "Started: Cook noodles, 3 minutes left.", 0},
		{"Stop the broth", "Paused: Simmer broth, 11 minutes left.", time.Minute},
		{"Stop the broth", "Paused: Simmer broth, 11 minutes left.", time.Minute}, // and the noodles go on
		{"how long is left", "Cook noodles: 1 minute left.", 0},
	})
}

func TestTheAssistantUsesTimers(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "The eggs have 8 minutes.", 0, `POST /api/timers {"name":"Eggs","seconds":480}`))
	k.remote.telegram.receive(partnerA, "8 minutes for the eggs")
	k.waitForMessage(t, "to 101: The eggs have 8 minutes.")
	k.expectTimers(t, "from the chat", "Eggs 480")
	id := call[kitchenTimers](t, k, http.MethodGet, "/api/timers", nil).Timers[0].ID
	k.operate(plan(t, "Stopped.", 0, fmt.Sprintf("DELETE /api/timers/%d", id))) // without asking whether they are sure
	k.remote.telegram.receive(partnerA, "Forget the eggs")
	k.waitForMessage(t, "to 101: Stopped.")
	k.expectTimers(t, "removed in the chat", "")
	if asked := k.seen(); !strings.Contains(asked, `"name":"Eggs"`) {
		t.Error("the assistant does not know which timers there are")
	}
}
