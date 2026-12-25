package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

const alertRetry = 10 * time.Second

// Alerts tells the household when a timer has ended, even when every screen is asleep.
type Alerts struct {
	repo   *repo.Cooking
	hub    *events.Hub
	notify func(ctx context.Context, text string) error
	now    func() time.Time
}

// NewAlerts returns an Alerts service. Without notify only the screens are told.
func NewAlerts(r *repo.Cooking, hub *events.Hub, notify func(context.Context, string) error, now func() time.Time) *Alerts {
	return &Alerts{repo: r, hub: hub, notify: notify, now: now}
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
		if time.Now().Before(waitUntil) {
			continue
		}
		if err := s.send(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "timer alert failed, will retry", "err", err)
			waitUntil = time.Now().Add(alertRetry)
		}
	}
}

func (s *Alerts) send(ctx context.Context) error {
	due, err := s.repo.DueTimers(ctx, s.now())
	if err != nil {
		return err
	}
	for _, d := range due {
		if s.notify != nil {
			if err := s.notify(ctx, "⏰ "+d.RecipeTitle+": "+d.Label+" is done!"); err != nil {
				return err
			}
		}
		if err := s.repo.MarkNotified(ctx, d); err != nil {
			return err
		}
		s.hub.Publish(TopicCooking)
	}
	return nil
}
