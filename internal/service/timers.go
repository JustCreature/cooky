package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicTimers is published when a timer that does not belong to a recipe starts, changes, ends or disappears.
const TopicTimers = "timers"

const (
	mostTimers = 20
	mostGone   = 20
	goneTime   = time.Hour       // for so long, somebody can want a timer back
	atOnce     = 3 * time.Second // between timers that were removed together
)

// Timers manages countdowns and stopwatches that do not belong to a recipe.
type Timers struct {
	repo *repo.Timers
	hub  *events.Hub
	now  func() time.Time

	mu   sync.Mutex
	gone []goneTimer // the newest is the last. Only in memory: after an hour, nobody wants them back

	// Did hears what happens to the timers of an improvisation, in words, because its recipe needs the times.
	Did func(ctx context.Context, improvisation int64, what string)
}

// goneTimer is a timer as it was before somebody has stopped or removed it.
type goneTimer struct {
	domain.KitchenTimer
	at time.Time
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
// It can wait until somebody starts it, and tell the household something on the way: when some seconds are left, or counted.
func (s *Timers) Start(ctx context.Context, name string, lasts time.Duration, waits bool, warn int) (domain.KitchenTimer, error) {
	now := s.now().UTC()
	t := domain.KitchenTimer{StartedAt: now}
	if lasts < 0 || lasts > domain.LongestTimer {
		return t, fmt.Errorf("%w: a timer runs for a second to %d hours", domain.ErrInvalid, int(domain.LongestTimer.Hours()))
	}
	if lasts > 0 {
		ends := now.Add(lasts)
		t.EndsAt = &ends
	}
	var err error
	if waits {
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
	t.Name = freeName(cmp.Or(shortName(name), "Timer 1"), others)
	t, err = s.repo.Create(ctx, t, now)
	t.Seconds = t.Counted(now)
	if err == nil && t.EndsAt != nil {
		s.did(ctx, t, ": %s", english.duration(t.Seconds))
	}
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
	waited := false
	t, err := s.repo.Update(ctx, id, now, func(t domain.KitchenTimer) (domain.KitchenTimer, error) {
		var err error
		waited = t.Left != nil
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
	switch {
	case err != nil:
	case change.AddSeconds > 0:
		s.did(ctx, t, ": %s more", english.duration(change.AddSeconds))
	case change.AddSeconds < 0:
		s.did(ctx, t, ": %s less", english.duration(-change.AddSeconds))
	case waited && t.EndsAt != nil:
		s.did(ctx, t, ": %s from now", english.duration(t.Seconds))
	case change.Running != nil && !*change.Running && !t.CountsDown(): // nobody has to remove it for the recipe to know that
		s.did(ctx, t, ": stopped after %s", english.duration(t.Seconds))
	}
	return t, s.changed(err)
}

// Remove deletes a timer: somebody has noticed that it is over, or does not need it any more.
func (s *Timers) Remove(ctx context.Context, id int64) error {
	timers, now, err := s.List(ctx)
	if err != nil {
		return err
	}
	if err := s.changed(s.repo.Delete(ctx, id)); err != nil {
		return err
	}
	for _, t := range timers {
		if t.ID == id {
			s.keep(t)
		}
		switch {
		case t.ID != id:
		case !t.CountsDown():
			s.did(ctx, t, " took %s", english.duration(t.Seconds))
		case !t.Over(now):
			s.did(ctx, t, ": stopped with %s", english.timeLeft(t.Seconds))
		case t.Seconds <= -30:
			s.did(ctx, t, ": noticed %s after the end", english.duration(-t.Seconds))
		}
	}
	return nil
}

// keep remembers how a timer was, for somebody who wants it back.
func (s *Timers) keep(t domain.KitchenTimer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gone = append(s.gone, goneTimer{t, s.now()})
	s.gone = s.gone[max(0, len(s.gone)-mostGone):]
}

// Restore brings back what was stopped or removed by mistake, as if that had never happened: a stopwatch has counted on. Without a name, these are all that
// went away together the last time.
func (s *Timers) Restore(ctx context.Context, name string) ([]domain.KitchenTimer, error) {
	now := s.now()
	s.mu.Lock()
	gone := slices.DeleteFunc(slices.Clone(s.gone), func(t goneTimer) bool { return now.Sub(t.at) > goneTime })
	s.mu.Unlock()
	all := make([]domain.KitchenTimer, len(gone))
	for i, t := range gone {
		all[i] = t.KitchenTimer
	}
	meant := map[int64]bool{}
	if saysName(name) {
		if named := named(all, name); len(named) > 0 {
			meant[named[len(named)-1].ID] = true
		}
	} else if len(gone) > 0 {
		for _, t := range gone {
			meant[t.ID] = gone[len(gone)-1].at.Sub(t.at) <= atOnce
		}
	}
	others, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	var back []domain.KitchenTimer
	for i, t := range all {
		if !meant[t.ID] || slices.ContainsFunc(all[i+1:], func(o domain.KitchenTimer) bool { return o.ID == t.ID }) { // stopped, and removed later
			continue
		}
		if slices.ContainsFunc(others, func(o domain.KitchenTimer) bool { return o.ID == t.ID }) { // it was only stopped
			t, err = s.repo.Update(ctx, t.ID, now, func(stopped domain.KitchenTimer) (domain.KitchenTimer, error) {
				stopped.StartedAt, stopped.EndsAt, stopped.StoppedAt, stopped.Left = t.StartedAt, t.EndsAt, t.StoppedAt, t.Left
				return stopped, nil
			})
		} else {
			t.Name = freeName(t.Name, others)
			t, err = s.repo.Create(ctx, t, now)
		}
		if err != nil {
			return back, err
		}
		t.Seconds = t.Counted(now)
		back, others = append(back, t), append(others, t)
	}
	s.mu.Lock()
	s.gone = slices.DeleteFunc(s.gone, func(t goneTimer) bool { return meant[t.ID] })
	s.mu.Unlock()
	return back, s.changed(nil)
}

func (s *Timers) did(ctx context.Context, t domain.KitchenTimer, format string, args ...any) {
	if s.Did != nil && t.ImprovisationID != nil {
		s.Did(ctx, *t.ImprovisationID, t.Name+fmt.Sprintf(format, args...))
	}
}

func (s *Timers) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicTimers)
	}
	return err
}

// shortName makes "eggs" from a conversation look like the "Eggs" that people type.
func shortName(name string) string {
	letters := []rune(capital(strings.Join(strings.Fields(name), " ")))
	return strings.TrimSpace(string(letters[:min(len(letters), domain.LongestTimerName)]))
}

// capital makes the first letter of a name a big one.
func capital(name string) string {
	letters := []rune(name)
	if len(letters) == 0 {
		return ""
	}
	letters[0] = unicode.ToUpper(letters[0])
	return string(letters)
}

// freeName adds a number to a name that another timer has: "Eggs 2". Without a name, they are "Timer 1", "Timer 2" and so on.
func freeName(name string, others []domain.KitchenTimer) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(others, func(t domain.KitchenTimer) bool { return strings.EqualFold(t.Name, name) })
	}
	free := name
	name = strings.TrimSuffix(name, " 1")
	for n := 2; taken(free); n++ {
		free = fmt.Sprintf("%s %d", name, n)
	}
	return free
}
