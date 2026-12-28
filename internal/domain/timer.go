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
// noticed it. A stopwatch has none and counts up until somebody stops it.
type KitchenTimer struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	StartedAt time.Time  `json:"started_at"`
	EndsAt    *time.Time `json:"ends_at,omitempty" doc:"Only of a countdown, which counts the overtime after that. A timer without it is a stopwatch"`
	StoppedAt *time.Time `json:"stopped_at,omitempty" doc:"Of a stopwatch that was stopped, so it shows the time until then"`
	Seconds   int        `json:"seconds" doc:"When this was sent: what is left of a countdown, negative in overtime, or what a stopwatch has counted"`
}

// Counted is the time left of a countdown in seconds, negative in overtime, and the time that a stopwatch has counted.
func (t KitchenTimer) Counted(now time.Time) int {
	if t.EndsAt != nil {
		return int(t.EndsAt.Sub(now).Round(time.Second) / time.Second)
	}
	if t.StoppedAt != nil {
		now = *t.StoppedAt
	}
	return max(0, int(now.Sub(t.StartedAt)/time.Second))
}

// Over reports whether a countdown has ended.
func (t KitchenTimer) Over(now time.Time) bool { return t.EndsAt != nil && !t.EndsAt.After(now) }

// Extended moves the end of a countdown. In overtime, more time counts from now. Less time can end it, but not push it into overtime.
func (t KitchenTimer) Extended(by time.Duration, now time.Time) (KitchenTimer, error) {
	if t.EndsAt == nil {
		return t, fmt.Errorf("%w: %s counts up, so it has no end", ErrInvalid, t.Name)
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
		return t, fmt.Errorf("%w: a timer can run for %d hours at most", ErrInvalid, int(LongestTimer.Hours()))
	}
	ends = ends.UTC()
	t.EndsAt = &ends
	return t, nil
}

// Stopped ends a stopwatch.
func (t KitchenTimer) Stopped(now time.Time) (KitchenTimer, error) {
	if t.EndsAt != nil {
		return t, fmt.Errorf("%w: %s is a countdown, so remove it instead", ErrInvalid, t.Name)
	}
	if t.StoppedAt == nil {
		now = now.UTC()
		t.StoppedAt = &now
	}
	return t, nil
}

// TimerChange is what can change about a KitchenTimer. What is missing stays as it was.
type TimerChange struct {
	Name       *string `json:"name,omitempty" maxLength:"24"`
	AddSeconds int     `json:"add_seconds,omitempty" minimum:"-86400" maximum:"86400" doc:"Of a countdown: how much longer it runs, or shorter when it is negative. When it is over already, the time counts from now"`
	Stop       bool    `json:"stop,omitempty" doc:"Of a stopwatch: ends it, and keeps the time on the screen until somebody removes it"`
}
