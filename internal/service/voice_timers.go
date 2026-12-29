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
	said, known := saysName(wish.Timer), false
	if meant := named(timers, wish.Timer); len(meant) > 0 {
		timers, step, said, known = meant, nil, true, true
	} else if meantStep(steps, wish.Timer, now) != nil {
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
	allOver := len(over) == len(timers)
	switch {
	case !said && (len(over) == 1 || len(over) > 1 && wish.Kind == voiceStop):
		timers, step = over, nil
	case !said && len(over) == 0 && step != nil && step.Remaining(now) <= 0:
		return "", false, nil
	case known && allOver && wish.Kind == voiceStop:
	case len(timers) > 1, step != nil, said && !known: // never do something with another one than people have said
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

// saysName reports whether somebody has said which timer they mean, and not only "the timer".
func saysName(said string) bool {
	return !slices.Contains([]string{"", "timer", "the timer", "der timer", "den timer"}, plainWords(said))
}

// meantStep returns the step whose name somebody has said, or nil. Of several, it is the one that needs somebody first.
func meantStep(steps []domain.Timer, name string, now time.Time) *domain.Timer {
	similar := slices.DeleteFunc(slices.Clone(steps), func(t domain.Timer) bool { return !soundsLike(t.Label, name) })
	if meant := cmp.Or(soonest(similar, domain.TimerRunning, now), soonest(similar, domain.TimerPaused, now)); meant != nil {
		return meant
	}
	for i, t := range similar {
		if t.Status == domain.TimerIdle || i == len(similar)-1 {
			return &similar[i]
		}
	}
	return nil
}

func soundsLike(name, said string) bool {
	name, said = plainWords(name), plainWords(said)
	return name != "" && said != "" && (strings.Contains(name, said) || strings.Contains(said, name))
}
