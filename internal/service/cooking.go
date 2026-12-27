package service

import (
	"context"
	"fmt"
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
	fridge  *Fridge
	hub     *events.Hub
	now     func() time.Time
}

// NewCooking returns a Cooking service.
func NewCooking(r *repo.Cooking, recipes *repo.Recipes, fridge *Fridge, hub *events.Hub, now func() time.Time) *Cooking {
	return &Cooking{repo: r, recipes: recipes, fridge: fridge, hub: hub, now: now}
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
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return err
	}
	if err := s.repo.Start(ctx, recipe, likelyUsed(recipe, products), s.now()); err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)
	return nil
}

// likelyUsed suggests the amounts of the recipe, so that people only have to correct what they did differently.
func likelyUsed(recipe domain.Recipe, products []domain.Product) []domain.Used {
	var used []domain.Used
	for _, i := range recipe.Ingredients {
		for _, p := range products {
			if i.ProductID == nil || *i.ProductID != p.ID {
				continue
			}
			if grams, ok := p.Grams(i.Amount, i.Unit); ok && grams > 0 {
				used = append(used, domain.Used{ProductID: &p.ID, Name: p.Name, Grams: grams, Macros: p.In(grams), Origin: p.Origin})
			}
		}
	}
	return used
}

// Use records that a product goes into the dish.
func (s *Cooking) Use(ctx context.Context, productID int64, amount float64, unit string) error {
	session, err := s.session(ctx)
	if err != nil {
		return err
	}
	product, err := s.fridge.Product(ctx, productID)
	if err != nil {
		return err
	}
	grams, ok := product.Grams(amount, unit)
	if !ok {
		return fmt.Errorf("%w: enter the weight of one piece of %s in the fridge first", domain.ErrInvalid, product.Name)
	}
	return s.changed(s.repo.AddUsed(ctx, session.ID, domain.Used{
		ProductID: &product.ID, Name: product.Name, Grams: grams, Macros: product.In(grams), Origin: product.Origin,
	}))
}

// CorrectUsed changes how much of a product went into the dish.
func (s *Cooking) CorrectUsed(ctx context.Context, id int64, grams float64) error {
	session, err := s.session(ctx)
	if err != nil {
		return err
	}
	for _, u := range session.Used {
		if u.ID != id {
			continue
		}
		if u.ProductID != nil { // the nutrition may have been entered after cooking started
			product, err := s.fridge.Product(ctx, *u.ProductID)
			if err != nil {
				return err
			}
			u.Macros, u.Origin = product.In(grams), product.Origin
		} else if u.Grams > 0 {
			u.Macros = u.Times(grams / u.Grams)
		}
		u.Grams = grams
		return s.changed(s.repo.UpdateUsed(ctx, u))
	}
	return domain.ErrNotFound
}

// RemoveUsed says that a product did not go into the dish.
func (s *Cooking) RemoveUsed(ctx context.Context, id int64) error {
	return s.changed(s.repo.RemoveUsed(ctx, id))
}

func (s *Cooking) session(ctx context.Context) (*domain.Session, error) {
	session, err := s.repo.Active(ctx)
	if err == nil && session == nil {
		err = fmt.Errorf("%w: nothing is being cooked", domain.ErrNotFound)
	}
	return session, err
}

func (s *Cooking) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicCooking)
	}
	return err
}

// ControlTimer applies one of the domain timer actions and returns the timer as it is afterwards.
func (s *Cooking) ControlTimer(ctx context.Context, timerID int64, action string, deltaSec int) (domain.Timer, error) {
	now := s.now()
	var changed domain.Timer
	err := s.repo.UpdateTimer(ctx, timerID, now, func(t domain.Timer) (domain.Timer, error) {
		var err error
		changed, err = t.Apply(action, deltaSec, now)
		return changed, err
	})
	if err != nil {
		return changed, err
	}
	s.hub.Publish(TopicCooking)
	return changed, nil
}

// Finish ends the active session. Timers that were started but not stopped end now.
// With a meal, the dish goes into the food diary of the people who ate it.
func (s *Cooking) Finish(ctx context.Context, completed bool, meal *domain.MealLog) error {
	now := s.now()
	err := s.repo.Finish(ctx, now, func(session *domain.Session) ([]domain.MacroEntry, error) {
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
				return nil, err
			}
			session.Timers[i] = done
		}
		if completed && meal != nil {
			return split(*session, *meal)
		}
		return nil, nil
	})
	if err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)
	s.hub.Publish(TopicRecipes)
	s.hub.Publish(TopicFridge) // the dish is off the plan, and off the shopping list
	if meal != nil {
		s.hub.Publish(TopicMacros)
	}
	return nil
}

// split divides the dish between both people.
func split(session domain.Session, meal domain.MealLog) ([]domain.MacroEntry, error) {
	total, origin := session.Total()
	if total.Kcal == 0 {
		return nil, fmt.Errorf("%w: add the products you used before logging the meal", domain.ErrInvalid)
	}
	var eaten []domain.MacroEntry
	for _, share := range []struct {
		person  string
		percent int
	}{{domain.People[0], meal.Percent}, {domain.People[1], 100 - meal.Percent}} {
		if share.percent <= 0 {
			continue
		}
		eaten = append(eaten, domain.MacroEntry{
			Date: meal.Date, Person: share.person, Meal: meal.Meal, Name: session.RecipeTitle, SessionID: &session.ID,
			Amount: fmt.Sprintf("%d%%", share.percent), Macros: total.Times(float64(share.percent) / 100), Origin: origin,
		})
	}
	return eaten, nil
}
