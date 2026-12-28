package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

const alertRetry = 10 * time.Second

// Alerts tells the household when a timer has ended, even when every screen is asleep.
type Alerts struct {
	timers map[string]dueTimers // by topic
	hub    *events.Hub
	notify func(ctx context.Context, text string) error
	now    func() time.Time
}

// dueTimers are timers that end by themselves.
type dueTimers interface {
	DueTimers(ctx context.Context, now time.Time) ([]domain.DueTimer, error)
	MarkNotified(ctx context.Context, d domain.DueTimer) error
}

// NewAlerts returns an Alerts service. Without notify only the screens are told.
func NewAlerts(cooking *repo.Cooking, timers *repo.Timers, hub *events.Hub, notify func(context.Context, string) error, now func() time.Time) *Alerts {
	return &Alerts{timers: map[string]dueTimers{TopicCooking: cooking, TopicTimers: timers}, hub: hub, notify: notify, now: now}
}

// Run checks the timers every second until ctx ends.
func (s *Alerts) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var waitUntil time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if s.now().Before(waitUntil) {
			continue
		}
		for topic, timers := range s.timers {
			if err := s.send(ctx, topic, timers); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "timer alert failed, will retry", "err", err)
				waitUntil = s.now().Add(alertRetry)
			}
		}
	}
}

func (s *Alerts) send(ctx context.Context, topic string, timers dueTimers) error {
	due, err := timers.DueTimers(ctx, s.now())
	if err != nil {
		return err
	}
	for _, d := range due {
		if s.notify != nil {
			text := "⏰ " + d.Label + ": time is up!"
			switch {
			case d.Left > 0:
				text = "⏳ " + d.Label + ": " + english.timeLeft(d.Left)
			case d.Counted > 0:
				text = "⏳ " + d.Label + ": " + english.duration(d.Counted)
			case d.RecipeTitle != "":
				text = "⏰ " + d.RecipeTitle + ": " + d.Label + " is done!"
			}
			if err := s.notify(ctx, text); err != nil {
				return err
			}
		}
		if err := timers.MarkNotified(ctx, d); err != nil {
			return err
		}
		s.hub.Publish(topic)
	}
	return nil
}
