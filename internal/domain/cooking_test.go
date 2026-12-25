package domain

import (
	"errors"
	"testing"
	"time"
)

func TestTimer(t *testing.T) {
	type step struct {
		wait   time.Duration
		action string
		delta  int
	}
	const sec = time.Second
	for _, tc := range []struct {
		name      string
		steps     []step
		status    string
		remaining int
		actual    int // -1 when there is none
	}{
		{"counts down", []step{{0, "start", 0}, {40 * sec, "", 0}}, "running", 80, -1},
		{"pause stops the clock", []step{{0, "start", 0}, {30 * sec, "pause", 0}, {time.Hour, "", 0}}, "paused", 90, -1},
		{"pauses do not count as cooking", []step{{0, "start", 0}, {30 * sec, "pause", 0}, {time.Hour, "start", 0}, {10 * sec, "done", 0}}, "done", 120, 40},
		{"overtime counts", []step{{0, "start", 0}, {150 * sec, "done", 0}}, "done", 120, 150},
		{"overtime can be paused", []step{{0, "start", 0}, {150 * sec, "pause", 0}}, "paused", -30, -1},
		{"adding time does not change time spent", []step{{0, "start", 0}, {30 * sec, "adjust", 60}, {30 * sec, "done", 0}}, "done", 180, 60},
		{"adding time in overtime", []step{{0, "start", 0}, {130 * sec, "adjust", 60}}, "running", 50, -1},
		{"removing too much ends the timer now", []step{{0, "start", 0}, {90 * sec, "adjust", -60}}, "running", 0, -1},
		{"removing time in overtime changes nothing", []step{{0, "start", 0}, {130 * sec, "adjust", -60}}, "running", -10, -1},
		{"adjust before start", []step{{0, "adjust", 60}, {0, "start", 0}}, "running", 180, -1},
		{"adjust while paused", []step{{0, "start", 0}, {20 * sec, "pause", 0}, {0, "adjust", -60}, {0, "start", 0}}, "running", 40, -1},
		{"forgot to stop: correct the duration", []step{{0, "start", 0}, {300 * sec, "done", 0}, {0, "adjust", -60}}, "done", 120, 240},
		{"reset starts over", []step{{0, "start", 0}, {0, "adjust", 60}, {50 * sec, "done", 0}, {0, "reset", 0}}, "idle", 120, -1},
		{"done without starting has no duration", []step{{0, "done", 0}}, "done", 120, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC)
			timer := Timer{EstSec: 120, Status: TimerIdle}
			for _, s := range tc.steps {
				now = now.Add(s.wait)
				if s.action == "" {
					continue
				}
				var err error
				if timer, err = timer.Apply(s.action, s.delta, now); err != nil {
					t.Fatalf("%s: %v", s.action, err)
				}
			}
			actual := -1
			if timer.ActualSec != nil {
				actual = *timer.ActualSec
			}
			if timer.Status != tc.status || timer.Remaining(now) != tc.remaining || actual != tc.actual {
				t.Errorf("got %s, %ds left, actual %d; want %s, %ds left, actual %d",
					timer.Status, timer.Remaining(now), actual, tc.status, tc.remaining, tc.actual)
			}
		})
	}
}

func TestTimerRejectsImpossibleActions(t *testing.T) {
	now := time.Now()
	if _, err := (Timer{Status: TimerIdle, EstSec: 60}).Apply(ActionPause, 0, now); !errors.Is(err, ErrConflict) {
		t.Errorf("pause while idle: %v", err)
	}
	if _, err := (Timer{Status: TimerIdle}).Apply(ActionStart, 0, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("start without a duration: %v", err)
	}
}
