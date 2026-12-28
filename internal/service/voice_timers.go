package service

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// startTimer starts a countdown or a stopwatch that does not belong to the recipe.
func (s *Voice) startTimer(ctx context.Context, wish voiceWish, l language) (string, error) {
	lasts := wish.length()
	switch {
	case wish.Kind == voiceWatch:
		lasts = 0
	case lasts == 0:
		return l.say("How long should the timer run?"), nil
	}
	timer, err := s.timers.Start(ctx, wish.Timer, lasts)
	if err != nil {
		return "", err
	}
	if timer.EndsAt == nil {
		return l.say("Started: %s. It counts until you stop it.", timer.Name), nil
	}
	return l.say("Started: %s, %s.", timer.Name, l.timeLeft(timer.Seconds)), nil
}

// ownTimer does what somebody wants with the timers that do not belong to the recipe. It returns false when one of its steps is meant.
func (s *Voice) ownTimer(ctx context.Context, steps []domain.Timer, wish voiceWish, l language) (string, bool, error) {
	if wish.Kind != voiceStop && wish.Kind != voiceLeft && wish.Kind != voiceAdjust {
		return "", false, nil
	}
	timers, now, err := s.timers.List(ctx)
	if err != nil || len(timers) == 0 {
		return "", false, err
	}
	step := cmp.Or(soonest(steps, domain.TimerRunning, now), soonest(steps, domain.TimerPaused, now))
	if meant := named(timers, wish.Timer); len(meant) > 0 {
		timers, step = meant, nil
	} else if slices.ContainsFunc(steps, func(t domain.Timer) bool { return soundsLike(t.Label, wish.Timer) }) {
		return "", false, nil
	}

	var replies []string
	if wish.Kind == voiceLeft {
		for _, t := range timers {
			replies = append(replies, l.say("%s: %s.", t.Name, l.counted(t, now)))
		}
		if step != nil {
			replies = append(replies, l.say("%s: %s.", step.Label, l.timeLeft(step.Remaining(now))))
		}
		return strings.Join(replies, " "), true, nil
	}
	// Without a name, people mean what is over: "stop" is for all of those, and "two more minutes" for the only one.
	over := slices.DeleteFunc(slices.Clone(timers), func(t domain.KitchenTimer) bool { return !t.Over(now) })
	switch {
	case len(over) == 1, len(over) > 1 && wish.Kind == voiceStop:
		timers, step = over, nil
	case len(over) == 0 && step != nil && step.Remaining(now) <= 0:
		return "", false, nil
	case len(timers) > 1 || step != nil:
		names := make([]string, 0, len(timers)+1)
		for _, t := range timers {
			names = append(names, t.Name)
		}
		if step != nil {
			names = append(names, step.Label)
		}
		return l.say("Which one: %s?", strings.Join(names, ", ")), true, nil
	}
	for _, t := range timers {
		reply, err := s.changeTimer(ctx, t, wish, now, l)
		if err != nil {
			return "", true, err
		}
		replies = append(replies, reply)
	}
	return strings.Join(replies, " "), true, nil
}

// changeTimer stops or extends one timer.
func (s *Voice) changeTimer(ctx context.Context, t domain.KitchenTimer, wish voiceWish, now time.Time, l language) (string, error) {
	switch {
	case wish.Kind == voiceAdjust && t.EndsAt == nil:
		return l.say("%s counts up, so it has no end.", t.Name), nil
	case wish.Kind == voiceAdjust && wish.length() == 0:
		return l.say("By how many minutes?"), nil
	case wish.Kind == voiceAdjust:
		t, err := s.timers.Change(ctx, t.ID, domain.TimerChange{AddSeconds: int(wish.length() / time.Second)})
		return l.say("%s: %s.", t.Name, l.counted(t, now)), err
	case t.EndsAt == nil && t.StoppedAt == nil: // it stays on the screen, so that people can read the time
		t, err := s.timers.Change(ctx, t.ID, domain.TimerChange{Stop: true})
		return l.say("%s: %s.", t.Name, l.counted(t, now)), err
	case t.EndsAt != nil && !t.Over(now):
		return l.say("Stopped: %s, %s.", t.Name, l.counted(t, now)), s.timers.Remove(ctx, t.ID)
	default:
		return l.say("%s is done.", t.Name), s.timers.Remove(ctx, t.ID)
	}
}

// counted says what a timer shows: the time left of a countdown, or the time so far.
func (l language) counted(t domain.KitchenTimer, now time.Time) string {
	if t.EndsAt != nil {
		return l.timeLeft(t.Counted(now))
	}
	return l.duration(t.Counted(now))
}

// named returns the timers with a name, as people say it: "the eggs" are "Eggs". The one with exactly this name goes before "Eggs 2".
func named(timers []domain.KitchenTimer, name string) []domain.KitchenTimer {
	var similar []domain.KitchenTimer
	if plainWords(name) == "" {
		return nil
	}
	for _, t := range timers {
		if plainWords(t.Name) == plainWords(name) {
			return []domain.KitchenTimer{t}
		}
		if soundsLike(t.Name, name) {
			similar = append(similar, t)
		}
	}
	return similar
}

func soundsLike(name, said string) bool {
	name, said = plainWords(name), plainWords(said)
	return name != "" && said != "" && (strings.Contains(name, said) || strings.Contains(said, name))
}
