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
		if timer.CountsDown() {
			mark = ""
		}
		if timer.Paused() {
			mark = "⏸" + mark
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
	k.changeTimer(t, dough.ID, map[string]any{"running": false, "name": "Bread"})
	k.clock.Advance(20 * time.Second)
	k.expectTimers(t, "more time counts from now", "Eggs 40, Bread ⏸↑150, Eggs 2 130, Timer -110, Stopwatch ↑170")
	k.changeTimer(t, eggs.ID, map[string]any{"add_seconds": -3600})
	k.expectTimers(t, "less time ends it", "Eggs 0, Bread ⏸↑150, Eggs 2 130, Timer -110, Stopwatch ↑170")

	path := fmt.Sprintf("/api/timers/%d", eggs.ID)
	if code, _ := k.send(t, http.MethodDelete, path, nil); code != http.StatusNoContent {
		t.Errorf("remove = %d", code)
	}
	k.expectTimers(t, "removed", "Bread ⏸↑150, Eggs 2 130, Timer -110, Stopwatch ↑170")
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

// "Stop all timers" and "stop the 3 minutes timer" did nothing but ask which one.
func TestVoiceMeansAllTimersOrOneByItsTime(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.timer(t, 2, "start", 0)
	for name, minutes := range map[string]int{"Eggs": 10, "Tea": 3, "Rice": 15} {
		k.startTimer(t, name, 60*minutes)
	}
	k.hears("Stop the 3 minutes timer", "stop", "3 minutes", 0, 0)
	k.hears("Pause the one with ten", "pause", "", 10, 0)
	k.hears("Stop the 7 minutes timer", "stop", "", 7, 0)
	k.hears("Pause all of them", "pause", "all", 0, 0)
	k.hears("Go on with all of them", "start", "all timers", 0, 0)
	k.hears("Stop all timers", "stop", "", 0, 0)
	k.hears("Stopp alle Timer", "stop", "", 0, 0)
	k.clock.Advance(20 * time.Second)
	k.conversation(t, "en", []voiceLine{
		{"Stop the 3 minutes timer", "Stopped: Tea, 2 minutes 40 seconds left.", 0},
		{"Pause the one with ten", "Paused: Eggs, 9 minutes 40 seconds left.", 0},
		{"Stop the 7 minutes timer", "Which one: Eggs, Rice, Simmer broth?", 0},
	})
	if got := k.say(t, "Pause all of them"); !strings.Contains(got, "Paused: Rice, 14 minutes") || !strings.Contains(got, "Paused: Simmer broth, 11 minutes") || strings.Contains(got, "Eggs") {
		t.Errorf("all paused: %q", got)
	}
	if got := k.say(t, "Go on with all of them"); strings.Count(got, "Started: ") != 3 {
		t.Errorf("all started: %q", got)
	}
	if got := k.say(t, "Stop all timers"); !strings.Contains(got, "Stopped: Eggs") || !strings.Contains(got, "Stopped: Rice") || !strings.Contains(got, "Paused: Simmer broth") {
		t.Errorf("all stopped: %q", got)
	}
	k.expectTimers(t, "after all", "")
	k.startTimer(t, "Bread", 3600)
	k.conversation(t, "en", []voiceLine{{"Stop the 7 minutes timer", "Which one: Bread, Simmer broth?", 0}}) // never another one
	k.startTimer(t, "Milk", 60)
	k.say(t, "Stop all timers")
	k.conversation(t, "en", []voiceLine{{"Stopp alle Timer", "No timer is running.", 0}})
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
	k.hears("Pause the broth", "pause", "broth", 0, 0)
	k.hears("Tell me when the broth has five minutes left", "warn", "broth", 5, 0)
	k.conversation(t, "en", []voiceLine{
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"start", "Started: Simmer broth, 12 minutes left.", 0},
		{"Stop the noodles", "Cook noodles has not started yet.", 0},
		{"How long do the noodles need", "Cook noodles has not started yet.", 0},
		{"Start the noodles", "Started: Cook noodles, 3 minutes left.", 0},
		{"Stop the broth", "Paused: Simmer broth, 11 minutes left.", time.Minute},
		{"Stop the broth", "Paused: Simmer broth, 11 minutes left.", time.Minute}, // and the noodles go on
		{"Pause the broth", "Paused: Simmer broth, 11 minutes left.", 0},
		{"Tell me when the broth has five minutes left", "I will tell you when Simmer broth has 5 minutes left.", 0},
		{"how long is left", "Cook noodles: 1 minute left.", 0},
	})
}

// "Tell me after ten minutes" is also for a stopwatch, which has no end.
func TestAStopwatchSaysHowFarItIs(t *testing.T) {
	k := start(t)
	k.hears("Time the bread", "stopwatch", "Bread", 0, 0)
	k.hears("Tell me after ten minutes", "warn", "", 10, 0)
	k.hears("Tell me after two minutes", "warn", "bread", 2, 0)
	k.hears("Tell me when it is time", "warn", "Bread", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"Tell me after ten minutes", "Nothing is cooking right now.", 0},
		{"Time the bread", "Started: Bread. It counts until you stop it.", 0},
		{"Tell me when it is time", "After how much time should I tell you?", 0},
		{"Tell me after ten minutes", "I will tell you when Bread has 10 minutes.", 3 * time.Minute},
		{"Tell me after two minutes", "Bread has already counted 3 minutes.", 0},
	})
	bread := call[kitchenTimers](t, k, http.MethodGet, "/api/timers", nil).Timers[0]
	if bread.Warn != 600 {
		t.Errorf("warns at %d s, want 600", bread.Warn)
	}
	if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/timers/%d", bread.ID), map[string]any{"warn_seconds": 60}); code != http.StatusUnprocessableEntity {
		t.Errorf("a warning in the past = %d, want 422", code)
	}
	k.changeTimer(t, bread.ID, map[string]any{"running": false}) // while it does not run, the time does not pass
	k.clock.Advance(time.Hour)
	k.runJobs(t)
	time.Sleep(1200 * time.Millisecond) // one check of the timers
	k.changeTimer(t, bread.ID, map[string]any{"running": true})
	k.clock.Advance(6 * time.Minute)
	time.Sleep(1200 * time.Millisecond)
	if sent := k.remote.telegram.messages(); strings.Contains(sent, "Bread") {
		t.Errorf("too early: %s", sent)
	}
	k.clock.Advance(time.Minute)
	k.waitForMessage(t, "to 101: ⏳ Bread: 10 minutes")
	call[any](t, k, http.MethodPost, "/api/timers", map[string]any{"name": "Rice", "warn_seconds": 60}) // at once
	k.clock.Advance(time.Minute)
	k.waitForMessage(t, "to 101: ⏳ Rice: 1 minute")
	time.Sleep(1200 * time.Millisecond)
	if sent := k.remote.telegram.messages(); strings.Count(sent, "to 101") != 2 {
		t.Errorf("sent %s", sent)
	}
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

func TestPausedAndPreparedTimers(t *testing.T) {
	k := start(t)
	eggs, dough := k.startTimer(t, "Eggs", 300), k.startTimer(t, "Dough", 0)
	tea := call[domain.KitchenTimer](t, k, http.MethodPost, "/api/timers", map[string]any{"name": "Tea", "seconds": 180, "waits": true})
	k.clock.Advance(time.Minute)
	for _, id := range []int64{eggs.ID, dough.ID, tea.ID} {
		k.changeTimer(t, id, map[string]any{"running": false}) // also what does not run
	}
	k.clock.Advance(10 * time.Minute)
	k.expectTimers(t, "paused", "Eggs ⏸240, Dough ⏸↑60, Tea ⏸180")
	k.changeTimer(t, eggs.ID, map[string]any{"add_seconds": 30})
	k.changeTimer(t, tea.ID, map[string]any{"add_seconds": -600})
	k.expectTimers(t, "changed", "Eggs ⏸270, Dough ⏸↑60, Tea ⏸1")
	for _, id := range []int64{eggs.ID, dough.ID} {
		k.changeTimer(t, id, map[string]any{"running": true})
	}
	k.clock.Advance(20 * time.Second)
	k.expectTimers(t, "they go on", "Eggs 250, Dough ↑80, Tea ⏸1")

	k.clock.Advance(5 * time.Minute)
	path := fmt.Sprintf("/api/timers/%d", eggs.ID)
	for what, change := range map[string]map[string]any{"pause what is over": {"running": false}, "a warning after the end": {"warn_seconds": 60}} {
		if code, answer := k.send(t, http.MethodPatch, path, change); code != 422 {
			t.Errorf("%s = %d %s, want 422", what, code, answer)
		}
	}
	for what, body := range map[string]map[string]any{
		"a stopwatch that waits": {"waits": true}, "a warning before the start": {"seconds": 60, "warn_seconds": 60},
	} {
		if code, answer := k.send(t, http.MethodPost, "/api/timers", body); code != 422 {
			t.Errorf("%s = %d %s, want 422", what, code, answer)
		}
	}
}

// "Tell me when one minute is left", for timers of both kinds.
func TestAWarningBeforeATimerIsOver(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.hears("Tell me when the broth has two minutes left", "warn", "broth", 2, 0)
	k.hears("Tell me when one minute is left", "warn", "", 1, 0)
	k.hears("Tell me when the tea has an hour left", "warn", "Tea", 60, 0)
	k.hears("Tell me before the end", "warn", "Tea", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0},
		{"start", "Started: Simmer broth, 12 minutes left.", 0},
		{"Tell me when the broth has two minutes left", "I will tell you when Simmer broth has 2 minutes left.", 0},
	})
	tea := call[domain.KitchenTimer](t, k, http.MethodPost, "/api/timers", map[string]any{"name": "Tea", "seconds": 180})
	k.conversation(t, "en", []voiceLine{
		{"Tell me when one minute is left", "Which one: Tea, Simmer broth?", 0},
		{"Tell me when the tea has an hour left", "Tea has less time than that: 3 minutes left.", 0},
		{"Tell me before the end", "How much time should be left then?", 0},
	})
	k.changeTimer(t, tea.ID, map[string]any{"warn_seconds": 60})
	k.runJobs(t)
	const teaSoon, brothSoon = "to 101: ⏳ Tea: 1 minute left", "to 101: ⏳ Simmer broth: 2 minutes left"
	k.clock.Advance(2 * time.Minute)
	k.waitForMessage(t, teaSoon)
	k.changeTimer(t, tea.ID, map[string]any{"add_seconds": 60}) // then there is something to say again
	k.clock.Advance(time.Minute)
	eventually(t, "second warning", func() bool { return strings.Count(k.remote.telegram.messages(), teaSoon) == 2 })
	k.clock.Advance(time.Minute)
	k.waitForMessage(t, "to 101: ⏰ Tea: time is up!")
	k.clock.Advance(6 * time.Minute)
	k.waitForMessage(t, brothSoon)
	time.Sleep(1200 * time.Millisecond) // one check of the timers
	if sent := k.remote.telegram.messages(); strings.Count(sent, teaSoon) != 2 || strings.Count(sent, brothSoon) != 1 || strings.Contains(sent, "is done!") {
		t.Errorf("sent %s", sent)
	}
}

func TestVoicePausesAndPreparesTimers(t *testing.T) {
	k := start(t)
	k.hears("Eight minutes for the eggs", "timer", "Eggs", 8, 0)
	k.hears("Prepare three minutes for the tea", "prepare", "Tea", 3, 0)
	k.hears("Pause the eggs", "pause", "Eggs", 0, 0)
	k.hears("Go on with the eggs", "start", "Eggs", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"Eight minutes for the eggs", "Started: Eggs, 8 minutes left.", 0},
		{"pause", "Paused: Eggs, 6 minutes left.", 2 * time.Minute},
		{"Pause the eggs", "Eggs is paused, 6 minutes left.", time.Minute},
		{"continue", "Started: Eggs, 6 minutes left.", 0},
		{"Go on with the eggs", "Eggs is already running, 5 minutes left.", time.Minute},
		{"Prepare three minutes for the tea", "Prepared: Tea, 3 minutes left. Say start when you need it.", 0},
		{"pause", "Paused: Eggs, 4 minutes left.", time.Minute}, // the tea does not run
		{"start", "Which one: Eggs, Tea?", 0},
		{"Go on with the eggs", "Started: Eggs, 4 minutes left.", 0},
		{"start", "Started: Tea, 3 minutes left.", 0},
		{"stop", "Which one: Eggs, Tea?", 0},
		{"pause", "Nothing is cooking right now.", 10 * time.Minute}, // both are over
		{"stop", "Eggs is done. Tea is done.", 0},
	})
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.conversation(t, "en", []voiceLine{
		{"Prepare three minutes for the tea", "Prepared: Tea, 3 minutes left. Say start when you need it.", 0},
		{"next step", "Step 2: Simmer broth. Add stock and miso.", 0}, // the first one has no timer
		{"start the timer", "Which one: Tea, Simmer broth?", 0},
		{"pause", "No timer is running.", 0},
	})
}
