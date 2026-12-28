package domain

import (
	"fmt"
	"time"
)

// Limits of a KitchenTimer.
const (
	LongestTimer     = 24 * time.Hour
	LongestTimerName = 24 // letters, because all timers share one line of the screen
)

// KitchenTimer counts time on its own, without a recipe. A countdown has an end, and after that it counts the overtime until somebody has
// noticed it. A stopwatch has none and counts up. Both can be paused.
type KitchenTimer struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	StartedAt time.Time  `json:"started_at"`
	EndsAt    *time.Time `json:"ends_at,omitempty" doc:"Only of a countdown that runs, which counts the overtime after that"`
	Left      *int       `json:"left_seconds,omitempty" doc:"Of a countdown that does not run, because it was paused or not started yet: what is left. A timer without this and without ends_at is a stopwatch"`
	StoppedAt *time.Time `json:"stopped_at,omitempty" doc:"Of a stopwatch that was paused, so it shows the time until then"`
	Warn      int        `json:"warn_seconds,omitempty" doc:"The household hears about a countdown when this much is left, and again when it is over, and about a stopwatch when it has counted this much"`
	Seconds   int        `json:"seconds" doc:"When this was sent: what is left of a countdown, negative in overtime, or what a stopwatch has counted"`

	ImprovisationID *int64 `json:"-"` // the dish that was on the stove when it was started
}

// Counted is the time left of a countdown in seconds, negative in overtime, and the time that a stopwatch has counted.
func (t KitchenTimer) Counted(now time.Time) int {
	if t.EndsAt != nil {
		return int(t.EndsAt.Sub(now).Round(time.Second) / time.Second)
	}
	if t.Left != nil {
		return *t.Left
	}
	if t.StoppedAt != nil {
		now = *t.StoppedAt
	}
	return max(0, int(now.Sub(t.StartedAt)/time.Second))
}

// CountsDown tells a countdown from a stopwatch.
func (t KitchenTimer) CountsDown() bool { return t.EndsAt != nil || t.Left != nil }

// Paused reports whether a timer does not run.
func (t KitchenTimer) Paused() bool { return t.Left != nil || t.StoppedAt != nil }

// Over reports whether a countdown has ended.
func (t KitchenTimer) Over(now time.Time) bool { return t.EndsAt != nil && !t.EndsAt.After(now) }

// Extended moves the end of a countdown. In overtime, more time counts from now. Less time can end it, but not push it into overtime.
func (t KitchenTimer) Extended(by time.Duration, now time.Time) (KitchenTimer, error) {
	if !t.CountsDown() {
		return t, fmt.Errorf("%w: %s counts up, so it has no end", ErrInvalid, t.Name)
	}
	if t.Left != nil {
		left := max(1, *t.Left+int(by/time.Second))
		if left > int(LongestTimer/time.Second) {
			return t, errTooLong
		}
		t.Left = &left
		return t, nil
	}
	ends := *t.EndsAt
	switch {
	case by > 0 && ends.Before(now):
		ends = now.Add(by)
	case by > 0 || ends.Add(by).After(now):
		ends = ends.Add(by)
	case ends.After(now):
		ends = now
	}
	if ends.Sub(now) > LongestTimer {
		return t, errTooLong
	}
	ends = ends.UTC()
	t.EndsAt = &ends
	return t, nil
}

var errTooLong = fmt.Errorf("%w: a timer can run for %d hours at most", ErrInvalid, int(LongestTimer.Hours()))

// Run starts a timer, or lets it go on after a pause. Without on, it pauses it. Nothing happens when it does that already.
func (t KitchenTimer) Run(on bool, now time.Time) (KitchenTimer, error) {
	now = now.UTC()
	switch {
	case t.Over(now) && !on:
		return t, fmt.Errorf("%w: %s is over", ErrInvalid, t.Name)
	case t.Paused() != on:
	case on && t.Left != nil:
		ends := now.Add(time.Duration(*t.Left) * time.Second)
		t.EndsAt, t.Left = &ends, nil
	case on:
		t.StartedAt, t.StoppedAt = t.StartedAt.Add(now.Sub(*t.StoppedAt)), nil
	case t.EndsAt != nil:
		left := max(1, t.Counted(now))
		t.Left, t.EndsAt = &left, nil
	default:
		t.StoppedAt = &now
	}
	return t, nil
}

// Warned makes a countdown tell the household when some seconds are left, and a stopwatch when it has counted so many. With 0, they say
// nothing any more.
func (t KitchenTimer) Warned(seconds int, now time.Time) (KitchenTimer, error) {
	if t.CountsDown() {
		if err := warnable(t.Name, seconds, t.Counted(now)); err != nil {
			return t, err
		}
	} else if seconds > 0 && seconds <= t.Counted(now) {
		return t, fmt.Errorf("%w: %s has already counted %d seconds", ErrInvalid, t.Name, t.Counted(now))
	}
	t.Warn = seconds
	return t, nil
}

// WarnAt is when the household hears about this timer before anybody asks. It is nil when that has passed, or when the timer does not run.
func (t KitchenTimer) WarnAt(now time.Time) *time.Time {
	if t.CountsDown() || t.Warn == 0 || t.Paused() {
		return WarnAt(t.EndsAt, t.Warn, now)
	}
	if at := t.StartedAt.Add(time.Duration(t.Warn) * time.Second).UTC(); at.After(now) {
		return &at
	}
	return nil
}

func warnable(name string, seconds, left int) error {
	if seconds < 0 || seconds > 0 && seconds >= left {
		return fmt.Errorf("%w: %s has only %d seconds left", ErrInvalid, name, max(0, left))
	}
	return nil
}

// WarnAt is when the household hears that a timer is almost over. It is nil when that has passed.
func WarnAt(ends *time.Time, seconds int, now time.Time) *time.Time {
	if ends == nil || seconds == 0 {
		return nil
	}
	at := ends.Add(-time.Duration(seconds) * time.Second).UTC()
	if !at.After(now) {
		return nil
	}
	return &at
}

// TimerChange is what can change about a KitchenTimer. What is missing stays as it was.
type TimerChange struct {
	Name       *string `json:"name,omitempty" maxLength:"24"`
	AddSeconds int     `json:"add_seconds,omitempty" minimum:"-86400" maximum:"86400" doc:"Of a countdown: how much longer it runs, or shorter when it is negative. When it is over already, the time counts from now"`
	Running    *bool   `json:"running,omitempty" doc:"false pauses a timer, which keeps its time, and true starts it or lets it go on. To get rid of a timer, remove it instead"`
	Warn       *int    `json:"warn_seconds,omitempty" minimum:"0" maximum:"86400" doc:"Tell the household when this much of a countdown is left, or when a stopwatch has counted this much in all. 0 for not any more"`
}
