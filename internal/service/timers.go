package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicTimers is published when a timer that does not belong to a recipe starts, changes, ends or disappears.
const TopicTimers = "timers"

const mostTimers = 20

// Timers manages countdowns and stopwatches that do not belong to a recipe.
type Timers struct {
	repo *repo.Timers
	hub  *events.Hub
	now  func() time.Time
}

// NewTimers returns a Timers service.
func NewTimers(r *repo.Timers, hub *events.Hub, now func() time.Time) *Timers {
	return &Timers{repo: r, hub: hub, now: now}
}

// List returns all timers and the time of the server, because the clock of a screen can be wrong.
func (s *Timers) List(ctx context.Context) ([]domain.KitchenTimer, time.Time, error) {
	timers, err := s.repo.List(ctx)
	now := s.now().UTC()
	for i, t := range timers { // models are bad at calculating with times
		timers[i].Seconds = t.Counted(now)
	}
	return timers, now, err
}

// Start starts a countdown, or a stopwatch when it lasts no time. No two timers have the same name, so that people can say which one they mean.
// A countdown can wait until somebody starts it, and tell the household when some seconds are left.
func (s *Timers) Start(ctx context.Context, name string, lasts time.Duration, waits bool, warn int) (domain.KitchenTimer, error) {
	now := s.now().UTC()
	t := domain.KitchenTimer{StartedAt: now}
	if lasts < 0 || lasts > domain.LongestTimer {
		return t, fmt.Errorf("%w: a timer runs for a second to %d hours", domain.ErrInvalid, int(domain.LongestTimer.Hours()))
	}
	usual := "Stopwatch"
	if lasts > 0 {
		ends := now.Add(lasts)
		t.EndsAt, usual = &ends, "Timer"
	}
	var err error
	if waits {
		if lasts == 0 {
			return t, fmt.Errorf("%w: a stopwatch cannot wait, so start it when you need it", domain.ErrInvalid)
		}
		if t, err = t.Run(false, now); err != nil {
			return t, err
		}
	}
	if warn != 0 {
		if t, err = t.Warned(warn, now); err != nil {
			return t, err
		}
	}
	others, err := s.repo.List(ctx)
	if err != nil {
		return t, err
	}
	if len(others) >= mostTimers {
		return t, fmt.Errorf("%w: there are %d timers already, so remove one first", domain.ErrConflict, mostTimers)
	}
	t.Name = freeName(cmp.Or(shortName(name), usual), others)
	t, err = s.repo.Create(ctx, t)
	t.Seconds = t.Counted(now)
	return t, s.changed(err)
}

// Change renames, extends, pauses or continues a timer and returns it as it is afterwards.
func (s *Timers) Change(ctx context.Context, id int64, change domain.TimerChange) (domain.KitchenTimer, error) {
	now := s.now()
	others, err := s.repo.List(ctx)
	if err != nil {
		return domain.KitchenTimer{}, err
	}
	others = slices.DeleteFunc(others, func(t domain.KitchenTimer) bool { return t.ID == id })
	t, err := s.repo.Update(ctx, id, now, func(t domain.KitchenTimer) (domain.KitchenTimer, error) {
		var err error
		if change.Name != nil && shortName(*change.Name) != "" {
			t.Name = freeName(shortName(*change.Name), others)
		}
		if change.AddSeconds != 0 {
			t, err = t.Extended(time.Duration(change.AddSeconds)*time.Second, now)
		}
		if err == nil && change.Running != nil {
			t, err = t.Run(*change.Running, now)
		}
		if err == nil && change.Warn != nil {
			t, err = t.Warned(*change.Warn, now)
		}
		return t, err
	})
	t.Seconds = t.Counted(now)
	return t, s.changed(err)
}

// Remove deletes a timer: somebody has noticed that it is over, or does not need it any more.
func (s *Timers) Remove(ctx context.Context, id int64) error {
	return s.changed(s.repo.Delete(ctx, id))
}

func (s *Timers) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicTimers)
	}
	return err
}

// shortName makes "eggs" from a conversation look like the "Eggs" that people type.
func shortName(name string) string {
	letters := []rune(strings.Join(strings.Fields(name), " "))
	if len(letters) == 0 {
		return ""
	}
	letters[0] = unicode.ToUpper(letters[0])
	return strings.TrimSpace(string(letters[:min(len(letters), domain.LongestTimerName)]))
}

// freeName adds a number to a name that another timer has: "Eggs 2".
func freeName(name string, others []domain.KitchenTimer) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(others, func(t domain.KitchenTimer) bool { return strings.EqualFold(t.Name, name) })
	}
	free := name
	for n := 2; taken(free); n++ {
		free = fmt.Sprintf("%s %d", name, n)
	}
	return free
}
