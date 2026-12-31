package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// ControlTimers does something with timers, also with those of the recipe on the stove.
func (s *Actions) ControlTimers(ctx context.Context, in domain.ControlTimers) (domain.Outcome, error) {
	settings, err := s.Settings.Get(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	wish := voiceWish{Timer: in.Name, Minutes: in.Minutes, Seconds: in.Seconds, All: in.All}
	wish.Kind = map[string]string{
		"start": voiceTimer, "prepare": voicePrepare, "stopwatch": voiceWatch, "pause": voicePause, "continue": voiceStart, "stop": voiceStop, "left": voiceLeft, "add": voiceAdjust, "warn": voiceWarn,
	}[in.What]
	if wish.Kind == voiceTimer && wish.length() == 0 { // one that waits for somebody to start it
		wish.Kind = voiceStart
	}
	reply, _, err := s.Clock.do(ctx, wish, replyLanguage(settings.Language))
	return domain.Outcome{Done: !strings.HasSuffix(reply, "?"), Text: reply}, err
}

// ChangeTask adds something to the kitchen tasks, or says that it is done.
func (s *Actions) ChangeTask(ctx context.Context, in domain.ChangeTask) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	_, tasks, err := s.Home.Today(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	tasks = slices.DeleteFunc(tasks, func(t domain.HomeItem) bool { return t.IsCompleted })
	all := make([]called, len(tasks))
	for i, t := range tasks {
		all[i] = called{name: t.Title}
	}
	found := closest(in.Title, all)
	switch {
	case !in.Done && !in.Remove:
		if slices.ContainsFunc(found, func(at int) bool { return sameName(tasks[at].Title, in.Title) }) {
			return did(k.l.say("Added to the tasks: %s", in.Title)), nil
		}
		task, err := s.Home.Add(ctx, domain.HomeItem{Type: domain.ItemTask, Title: in.Title})
		return did(k.l.say("Added to the tasks: %s", task.Title)), err
	case len(found) == 0:
		return k.not("There is no task %s.", in.Title)
	case len(found) > 1:
		var names []string
		for _, at := range found {
			names = append(names, tasks[at].Title)
		}
		return k.which(names)
	case in.Remove:
		return did(k.l.say("Off the tasks: %s.", tasks[found[0]].Title)), s.Home.Delete(ctx, tasks[found[0]].ID)
	}
	return did(k.l.say("%s is done.", tasks[found[0]].Title)), s.Home.SetCompleted(ctx, tasks[found[0]].ID, true)
}

// GiveFeedback stores what somebody says about the app.
func (s *Actions) GiveFeedback(ctx context.Context, in domain.GiveFeedback) (domain.Outcome, error) {
	settings, err := s.Settings.Get(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	return did(replyLanguage(settings.Language).say("Stored, thank you.")), s.Feedback.Store(ctx, domain.Feedback{Text: in.Text, Source: domain.FeedbackApp})
}

// LookUp finds what is too long for the description of the kitchen.
func (s *Actions) LookUp(ctx context.Context, in domain.LookUp) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	facts := ""
	switch in.What {
	case "day":
		facts, err = s.day(ctx, k, cmp.Or(in.Date, k.today))
	case "days":
		facts, err = s.days(ctx, k, cmp.Or(in.Date, k.now.AddDate(0, 0, -6).Format(time.DateOnly)), cmp.Or(in.To, k.today))
	default:
		found := k.find(in.Name)
		found = slices.DeleteFunc(found, func(f food) bool { return (f.recipe != nil) != (in.What == "recipe") })
		if len(found) == 0 {
			return domain.Outcome{}, fmt.Errorf("%w: there is no %s %q", domain.ErrNotFound, in.What, in.Name)
		}
		for _, f := range found {
			if f.product != nil {
				facts += k.details(*f.product) + "\n"
				continue
			}
			recipe, err := s.Recipes.Get(ctx, f.recipe.ID)
			if err != nil {
				return domain.Outcome{}, err
			}
			facts += k.recipeLine(recipe) + "\nSteps:\n"
			for _, step := range recipe.Steps {
				facts += fmt.Sprintf("%d. %s: %s\n", step.StepNum, step.Title, step.Text)
			}
		}
	}
	return domain.Outcome{Done: true, Facts: strings.TrimSpace(facts)}, err
}
