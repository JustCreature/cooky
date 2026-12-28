package domain

import (
	"fmt"
	"time"
)

// Session statuses.
const (
	SessionActive    = "active"
	SessionCompleted = "completed"
	SessionAbandoned = "abandoned"
)

// Timer statuses.
const (
	TimerIdle    = "idle"
	TimerRunning = "running"
	TimerPaused  = "paused"
	TimerDone    = "done"
)

// Timer actions.
const (
	ActionStart  = "start"
	ActionPause  = "pause"
	ActionDone   = "done"
	ActionReset  = "reset"
	ActionAdjust = "adjust"
)

// minIdleSec is the shortest length that -1m leaves on a timer before it is started.
const minIdleSec = 60

// Session is one time a recipe is cooked.
type Session struct {
	ID          int64     `json:"id"`
	RecipeID    int64     `json:"recipe_id"`
	RecipeTitle string    `json:"recipe_title"`
	Status      string    `json:"status" enum:"active,completed,abandoned"`
	StartedAt   time.Time `json:"started_at"`
	Timers      []Timer   `json:"timers" nullable:"false" doc:"One per recipe step, in order"`
	Used        []Used    `json:"used" nullable:"false" doc:"Fridge products that went into the dish"`
}

// Total is what the whole dish contains, and how reliable that is.
func (s Session) Total() (Macros, Origin) {
	var total Macros
	var blend Blend
	for _, u := range s.Used {
		total = total.Plus(u.Macros)
		blend.Add(u.Kcal, u.Origin)
	}
	return total, blend.Origin()
}

// Used is an amount of a product that went into the dish.
type Used struct {
	ID        int64   `json:"id"`
	ProductID *int64  `json:"product_id,omitempty"`
	Name      string  `json:"name"`
	Grams     float64 `json:"grams"`
	Macros
	Origin
}

// MealLog says who ate how much of the finished dish.
type MealLog struct {
	Date    string `json:"date" format:"date"`
	Meal    string `json:"meal" enum:"breakfast,lunch,dinner,snack"`
	Percent int    `json:"person1_percent" minimum:"0" maximum:"100" doc:"What person1 ate. The rest goes to person2"`
}

// Timer tracks one step of a session. A running timer that passes EndsAt keeps running,
// so the overtime counts towards the real duration.
type Timer struct {
	ID                 int64      `json:"id"`
	StepNum            int        `json:"step_num"`
	Label              string     `json:"label"`
	EstSec             int        `json:"est_sec" doc:"Estimate from the recipe, 0 when the step needs no timer"`
	AdjustSec          int        `json:"adjust_sec" doc:"How far the -1m and +1m taps moved the end"`
	EndsAt             *time.Time `json:"ends_at,omitempty" doc:"Set while running"`
	PausedRemainingSec *int       `json:"paused_remaining_sec,omitempty" doc:"Set while paused, negative in overtime"`
	ActualSec          *int       `json:"actual_sec,omitempty" doc:"Real duration, set when done"`
	Status             string     `json:"status" enum:"idle,running,paused,done"`
}

// DueTimer is a timer that ended and needs an alert.
type DueTimer struct {
	ID          int64
	Label       string
	RecipeTitle string // empty when it does not belong to a recipe
	EndsAt      time.Time
}

// Remaining is the time left in seconds, negative in overtime.
func (t Timer) Remaining(now time.Time) int {
	switch {
	case t.Status == TimerRunning && t.EndsAt != nil:
		return int(t.EndsAt.Sub(now).Round(time.Second) / time.Second)
	case t.Status == TimerPaused && t.PausedRemainingSec != nil:
		return *t.PausedRemainingSec
	default:
		return t.EstSec + t.AdjustSec
	}
}

// Apply returns the timer after an action. deltaSec is only used by ActionAdjust.
func (t Timer) Apply(action string, deltaSec int, now time.Time) (Timer, error) {
	switch {
	case t.EstSec == 0 && (action == ActionStart || action == ActionAdjust):
		return t, fmt.Errorf("%w: this step has no timer", ErrInvalid)

	case action == ActionStart && (t.Status == TimerIdle || t.Status == TimerPaused):
		return t.running(t.Remaining(now), now), nil

	case action == ActionPause && t.Status == TimerRunning:
		left := t.Remaining(now)
		t.Status, t.EndsAt, t.PausedRemainingSec = TimerPaused, nil, &left
		return t, nil

	case action == ActionDone && t.Status != TimerDone:
		if t.Status != TimerIdle { // a step that was never timed has no real duration
			spent := max(0, t.EstSec+t.AdjustSec-t.Remaining(now))
			t.ActualSec = &spent
		}
		t.Status, t.EndsAt, t.PausedRemainingSec = TimerDone, nil, nil
		return t, nil

	case action == ActionReset:
		t.Status, t.AdjustSec = TimerIdle, 0
		t.EndsAt, t.PausedRemainingSec, t.ActualSec = nil, nil, nil
		return t, nil

	case action == ActionAdjust:
		return t.adjust(deltaSec, now), nil

	default:
		return t, fmt.Errorf("%w: cannot %s a timer that is %s", ErrConflict, action, t.Status)
	}
}

func (t Timer) running(left int, now time.Time) Timer {
	ends := now.Add(time.Duration(left) * time.Second).UTC()
	t.Status, t.EndsAt, t.PausedRemainingSec = TimerRunning, &ends, nil
	return t
}

// adjust moves the end of an open timer, or corrects the duration of a finished one.
func (t Timer) adjust(delta int, now time.Time) Timer {
	if t.Status == TimerDone {
		if t.ActualSec != nil {
			corrected := max(0, *t.ActualSec+delta)
			t.ActualSec = &corrected
		}
		return t
	}
	before := t.Remaining(now)
	after := before + delta
	switch {
	case delta > 0: // in overtime the new time counts from now, otherwise the timer could stay expired
		after = max(before, 0) + delta
	case t.Status == TimerIdle: // starting it must not create a timer that is already over
		after = max(after, min(before, minIdleSec))
	default: // removing time can finish a timer, but not push it into overtime
		after = max(after, min(before, 0))
	}
	t.AdjustSec += after - before
	switch t.Status {
	case TimerRunning:
		return t.running(after, now)
	case TimerPaused:
		t.PausedRemainingSec = &after
	}
	return t
}
