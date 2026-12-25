package service

import (
	"context"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicCooking is published when the active session or one of its timers changes.
const TopicCooking = "cooking"

// Cooking runs the active cooking session. There is at most one.
type Cooking struct {
	repo    *repo.Cooking
	recipes *repo.Recipes
	hub     *events.Hub
	now     func() time.Time
}

// NewCooking returns a Cooking service.
func NewCooking(r *repo.Cooking, recipes *repo.Recipes, hub *events.Hub, now func() time.Time) *Cooking {
	return &Cooking{repo: r, recipes: recipes, hub: hub, now: now}
}

// Active returns the session in progress (or nil) and the server time that its timers refer to.
func (s *Cooking) Active(ctx context.Context) (*domain.Session, time.Time, error) {
	session, err := s.repo.Active(ctx)
	return session, s.now().UTC(), err
}

// Start begins cooking a recipe. Starting the recipe that is already active changes nothing.
func (s *Cooking) Start(ctx context.Context, recipeID int64) error {
	recipe, err := s.recipes.Get(ctx, recipeID)
	if err != nil {
		return err
	}
	if err := s.repo.Start(ctx, recipe, s.now()); err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)
	return nil
}

// ControlTimer applies one of the domain timer actions.
func (s *Cooking) ControlTimer(ctx context.Context, timerID int64, action string, deltaSec int) error {
	now := s.now()
	err := s.repo.UpdateTimer(ctx, timerID, now, func(t domain.Timer) (domain.Timer, error) {
		return t.Apply(action, deltaSec, now)
	})
	if err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)
	return nil
}

// Finish ends the active session. Timers that were started but not stopped end now.
func (s *Cooking) Finish(ctx context.Context, completed bool) error {
	now := s.now()
	err := s.repo.Finish(ctx, now, func(session *domain.Session) error {
		session.Status = domain.SessionAbandoned
		if completed {
			session.Status = domain.SessionCompleted
		}
		for i, t := range session.Timers {
			if t.Status != domain.TimerRunning && t.Status != domain.TimerPaused {
				continue
			}
			done, err := t.Apply(domain.ActionDone, 0, now)
			if err != nil {
				return err
			}
			session.Timers[i] = done
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)
	s.hub.Publish(TopicRecipes)
	return nil
}
