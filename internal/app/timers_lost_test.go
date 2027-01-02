package app_test

import (
	"strings"
	"testing"
	"time"
)

// "Remove those two" removed all three, and with them a stopwatch that had run for two minutes. Nobody could bring it back.
func TestATimerThatWasRemovedByMistake(t *testing.T) {
	k := start(t)
	k.hears("Prepare a timer without an end, but don't start it yet", "prepare", "", 0, 0)
	k.hears("Prepare it, please", "prepare", "", 0, 0)
	k.hears("Start timer 1", "start", "Timer 1", 0, 0)
	k.hears("Two minutes for the tea", "timer", "Tea", 2, 0)
	k.hears("Time the dough", "stopwatch", "Dough", 0, 0)
	k.hears("Now remove those two", "stop", "all", 0, 0)
	k.hears("Tell me when timer 1 says four minutes", "warn", "Timer 1", 4, 0)
	k.hears("Remove timer 1", "stop", "Timer 1", 0, 0)
	k.hears("Tell me when timer 1 says five minutes", "warn", "Timer 1", 5, 0)
	k.hears("No, bring timer 1 back", "restore", "Timer 1", 0, 0)
	k.hears("Bring them back", "restore", "", 0, 0)
	k.hears("Remove the tea and the dough", "stop", "Tea, Dough", 0, 0)
	k.hears("Stop both", "stop", "", 0, 0)
	k.hears("Remove everything", "stop", "all", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"Bring them back", "No timer was removed lately.", 0},
		{"Prepare it, please", "How long should the timer run?", 0},
		{"Prepare a timer without an end, but don't start it yet", "Prepared: Timer 1, which counts up. Say start when you need it.", 0},
		{"Start timer 1", "Started: Timer 1, 0 seconds.", time.Minute},
		{"Two minutes for the tea", "Started: Tea, 2 minutes left.", time.Minute},
		{"Time the dough", "Started: Dough. It counts until you stop it.", 0},
		{"Now remove those two", "Stopped: Tea, 1 minute left. Dough is done.", time.Minute},
		{"Tell me when timer 1 says four minutes", "I will tell you when Timer 1 has 4 minutes.", 0},
		{"Remove timer 1", "Timer 1 is done.", 0},
		{"Tell me when timer 1 says five minutes", "There is no timer Timer 1.", 0},
		{"No, bring timer 1 back", "Timer 1 is back, 3 minutes.", time.Minute}, // it has counted on
		{"Bring them back", "Tea is back, time is up. Dough is back, 3 minutes.", time.Minute},
		{"Remove the tea and the dough", "Tea is done. Dough is done.", 0},
		{"Bring them back", "Tea is back, time is up. Dough is back, 3 minutes.", 0},
	})
	k.runJobs(t)
	k.clock.Advance(time.Minute)
	k.waitForMessage(t, "to 101: ⏳ Timer 1: 4 minutes") // the warning has come back, too
	k.conversation(t, "en", []voiceLine{{"Remove everything", "Timer 1 is done. Tea is done. Dough is done.", 0}})
	k.expectTimers(t, "in the end", "")
}

// "Those two" are the ones that the app has just talked about, whatever a model makes of it.
func TestThoseTwoTimers(t *testing.T) {
	k := start(t)
	for _, name := range []string{"Eggs", "Rice", "Tea", "Dough"} {
		k.startTimer(t, name, 600)
	}
	k.hears("How long do the eggs and the tea need?", "left", "Eggs, Tea", 0, 0)
	k.hears("Pause those two", "pause", "Rice, Tea", 0, 0)
	k.hears("Timer for the pasta", "timer", "Pasta", 9, 0)
	k.hears("Stop the last two timers", "stop", "all", 0, 0)
	k.hears("Remove both, the eggs and the rice", "stop", "Eggs, Rice", 0, 0)
	k.conversation(t, "en", []voiceLine{
		{"How long do the eggs and the tea need?", "Eggs: 10 minutes left. Tea: 10 minutes left.", 0},
		{"Pause those two", "Paused: Eggs, 10 minutes left. Paused: Tea, 10 minutes left.", 0},
		{"Timer for the pasta", "Started: Pasta, 9 minutes left.", 0},
		{"Stop the last two timers", "Stopped: Dough, 10 minutes left. Stopped: Pasta, 9 minutes left.", 0},
		{"Remove both, the eggs and the rice", "Stopped: Eggs, 10 minutes left. Stopped: Rice, 10 minutes left.", 0},
	})
	k.expectTimers(t, "in the end", "Tea ⏸600")
}

// The same through the action of the assistant, which has no words of the person.
func TestTheAssistantBringsATimerBack(t *testing.T) {
	k := atHome(t)
	k.steps(t, []step{
		{"timer", map[string]any{"what": "prepare", "name": "Dough"}, "Prepared: Dough, which counts up. Say start when you need it."},
		{"timer", map[string]any{"what": "continue", "name": "Dough"}, "Started: Dough, 0 seconds."},
		{"timer", map[string]any{"what": "start", "name": "Tea", "minutes": 3}, "Started: Tea, 3 minutes left."},
		{"timer", map[string]any{"what": "start", "name": "Rice", "minutes": 9}, "Started: Rice, 9 minutes left."},
		{"timer", map[string]any{"what": "remove", "name": "Tea, Rice"}, "Stopped: Tea, 3 minutes left. Stopped: Rice, 9 minutes left."},
	})
	k.clock.Advance(10 * time.Second)
	k.steps(t, []step{
		{"timer", map[string]any{"what": "stop", "name": "Dough"}, "Stopped: Dough, 10 seconds."},
		{"timer", map[string]any{"what": "restore", "name": "rice"}, "Rice is back, 8 minutes 50 seconds left."},
	})
	k.clock.Advance(time.Minute)
	k.steps(t, []step{{"timer", map[string]any{"what": "restore"}, "Dough is back, 1 minute 10 seconds."}})
	k.expectTimers(t, "two are back", "Dough ↑70, Rice 470")
	k.clock.Advance(2 * time.Hour)
	if got := k.act(t, "timer", map[string]any{"what": "restore", "name": "Tea"}); !strings.Contains(got, "No timer was removed lately.") {
		t.Errorf("after two hours: %s", got)
	}
}
