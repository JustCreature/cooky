package domain

import (
	"fmt"
	"math"
	"slices"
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
	ActionWarn   = "warn"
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
	Used        []Used    `json:"used" nullable:"false" doc:"What went into the dish: products of the fridge, and estimated food that is not in there"`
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

// Parts are the products that went into the dish.
func (s Session) Parts() []DishPart {
	parts := make([]DishPart, 0, len(s.Used))
	for _, u := range s.Used {
		parts = append(parts, PartOf(u))
	}
	return parts
}

// Follow makes the dish do what its recipe does after a change: its steps, and the products that go into it.
func (s *Session) Follow(before, after Recipe, products []Product) {
	timers := make([]Timer, 0, len(after.Steps))
	for _, step := range after.Steps {
		t := Timer{StepID: step.ID, Status: TimerIdle}
		if at := slices.IndexFunc(s.Timers, func(t Timer) bool { return t.StepID == step.ID }); at >= 0 {
			t = s.Timers[at]
		}
		t.StepNum, t.Label = step.StepNum, step.Title
		if t.Status == TimerIdle && t.EstSec != step.EstTimerSec { // people have set all others themselves
			t.EstSec, t.AdjustSec = step.EstTimerSec, 0
		}
		timers = append(timers, t)
	}
	s.Timers = timers
	was, is := before.Uses(products), after.Uses(products)
	for n, food := range append(slices.Clone(is), was...) {
		if n >= len(is) && slices.ContainsFunc(is, food.Same) {
			continue // the recipe still needs it
		}
		needs := gramsOf(is, food)
		grams := needs - gramsOf(was, food)
		if grams == 0 {
			continue
		}
		// Somebody may have corrected the amount already, so only the difference counts.
		at := -1
		var used []Used
		for _, u := range s.Used {
			if u.Same(food) {
				if grams += u.Grams; at >= 0 {
					continue // older sessions have one entry for every ingredient, also when two of them are the same product
				}
				at = len(used)
			}
			used = append(used, u)
		}
		if at < 0 {
			if grams > 0 {
				s.Used = append(s.Used, food.Of(needs))
			}
			continue
		}
		s.Used = used
		if grams < crumb {
			grams = needs
		}
		id := s.Used[at].ID
		s.Used[at] = food.Of(grams)
		if s.Used[at].ID = id; grams < crumb {
			s.Used = slices.Delete(s.Used, at, at+1)
		}
	}
}

// grams is how much the recipe needs of each product.
func (r Recipe) grams(products []Product) map[int64]float64 {
	all := map[int64]float64{}
	for _, i := range r.Ingredients {
		for _, p := range products {
			if i.IsOf(p.ID) {
				grams, _ := i.weigh(p)
				all[p.ID] += grams
			}
		}
	}
	return all
}

// Needing returns the changes after which a recipe needs this much of a product. When several ingredients are the same product, such as the
// butter for the dough and for the glaze, all of them change in proportion.
func (r Recipe) Needing(p Product, grams float64) []IngredientChange {
	var changes []IngredientChange
	needs := r.grams([]Product{p})[p.ID]
	for _, i := range r.Ingredients {
		per, ok := p.Grams(1, i.Unit)
		if !ok || !i.IsOf(p.ID) {
			continue
		}
		if needs == 0 { // "to taste" until now
			amount := Tenths(grams / per)
			return []IngredientChange{{ID: i.ID, Amount: &amount}}
		}
		if amount := Tenths(i.Amount * grams / needs); amount != i.Amount {
			changes = append(changes, IngredientChange{ID: i.ID, Amount: &amount})
		}
	}
	return changes
}

// AsCooked is the recipe with what really went into the dish.
func (r Recipe) AsCooked(s Session, products []Product) RecipeDraft {
	draft := RecipeDraft{Title: r.Title, Servings: r.Servings, EstTotalSec: r.EstTotalSec, Steps: slices.Clone(r.Steps), SourceURL: r.SourceURL, SourceType: r.SourceType}
	needs, used := r.grams(products), map[int64]float64{}
	for _, u := range s.Used {
		if u.ProductID != nil {
			used[*u.ProductID] += u.Grams
		}
	}
	measured := map[int64]Product{} // products of which the recipe did not say how much
	for _, p := range products {
		if used[p.ID] > 0 && needs[p.ID] == 0 {
			measured[p.ID] = p
		}
	}
	for _, i := range r.Ingredients {
		if i.ProductID == nil && i.Estimate != nil {
			if planned, ok := i.used(nil); ok {
				i.Amount = Tenths(i.Amount * gramsOf(s.Used, planned) / gramsOf(r.Uses(products), planned))
				if i.Amount == 0 {
					continue
				}
			}
		} else if i.ProductID != nil && needs[*i.ProductID] > 0 {
			i.Amount = Tenths(i.Amount * used[*i.ProductID] / needs[*i.ProductID])
			if i.Amount == 0 {
				continue
			}
		} else if i.ProductID != nil {
			if p, ok := measured[*i.ProductID]; ok {
				i.Amount, i.Unit = Tenths(used[p.ID]), p.weighedIn()
				delete(measured, p.ID)
			}
		}
		draft.Ingredients = append(draft.Ingredients, i)
	}
	for _, p := range products {
		if _, ok := measured[p.ID]; ok {
			draft.Ingredients = append(draft.Ingredients, Ingredient{ProductID: &p.ID, Name: p.Name, Amount: math.Round(used[p.ID]), Unit: p.weighedIn(), StoreCategory: p.Category})
		}
	}
	return draft
}

// Used is this product when some grams of it go into a dish.
func (p Product) Used(grams float64) Used {
	return Used{ProductID: &p.ID, Name: p.Name, Grams: grams, Macros: p.In(grams), Origin: p.Origin}
}

// Used is an amount of a product that went into the dish.
type Used struct {
	ID        int64   `json:"id"`
	ProductID *int64  `json:"product_id,omitempty"`
	Name      string  `json:"name"`
	Grams     float64 `json:"grams"`
	Macros
	Origin
	IsEstimated bool `json:"is_estimated,omitempty" doc:"The fridge does not have it, so its calories are estimated"`
}

// IsOf reports whether this is a product of the fridge.
func (u Used) IsOf(productID int64) bool { return u.ProductID != nil && *u.ProductID == productID }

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
	StepID             int64      `json:"-"` // stays the same when other steps move
	StepNum            int        `json:"step_num"`
	Label              string     `json:"label"`
	EstSec             int        `json:"est_sec" doc:"Estimate from the recipe, 0 when the step needs no timer"`
	AdjustSec          int        `json:"adjust_sec" doc:"How far the -1m and +1m taps moved the end"`
	EndsAt             *time.Time `json:"ends_at,omitempty" doc:"Set while running"`
	PausedRemainingSec *int       `json:"paused_remaining_sec,omitempty" doc:"Set while paused, negative in overtime"`
	ActualSec          *int       `json:"actual_sec,omitempty" doc:"Real duration, set when done"`
	Status             string     `json:"status" enum:"idle,running,paused,done"`
	WarnSec            int        `json:"warn_sec,omitempty" doc:"The household hears about it when this much is left, and again when it is over"`
}

// DueTimer is a timer that ended and needs an alert.
type DueTimer struct {
	ID          int64
	Label       string
	RecipeTitle string    // empty when it does not belong to a recipe
	At          time.Time // when that happened. Somebody can have changed the timer since then
	Left        int       // seconds, when it is not over yet, but somebody wants to know that
	Counted     int       // seconds, when a stopwatch has got so far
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

// Apply returns the timer after an action. deltaSec is only used by ActionAdjust, and by ActionWarn for the time that is left then.
func (t Timer) Apply(action string, deltaSec int, now time.Time) (Timer, error) {
	switch {
	case t.EstSec == 0 && (action == ActionStart || action == ActionAdjust || action == ActionWarn):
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

	case action == ActionWarn && t.Status != TimerDone:
		if err := warnable(t.Label, deltaSec, t.Remaining(now)); err != nil {
			return t, err
		}
		t.WarnSec = deltaSec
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
