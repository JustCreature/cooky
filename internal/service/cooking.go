package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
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
	recipes *Recipes
	fridge  *Fridge
	hub     *events.Hub
	zone    *time.Location
	now     func() time.Time
}

// NewCooking returns a Cooking service.
func NewCooking(r *repo.Cooking, recipes *Recipes, fridge *Fridge, hub *events.Hub, zone *time.Location, now func() time.Time) *Cooking {
	return &Cooking{repo: r, recipes: recipes, fridge: fridge, hub: hub, zone: zone, now: now}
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
	if recipe.IsDraft {
		return fmt.Errorf("%w: %s is an improvisation. Go on with it with POST /api/improvisations/%d/continue", domain.ErrInvalid, recipe.Title, recipeID)
	}
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return err
	}
	if err := s.repo.Start(ctx, recipe, likelyUsed(recipe, products), s.now().In(s.zone)); err != nil {
		return err
	}
	for _, topic := range []string{TopicCooking, TopicFridge, TopicMacros} { // an improvisation may have been paused
		s.hub.Publish(topic)
	}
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
			grams, ok := p.Grams(i.Amount, i.Unit)
			if !ok || grams <= 0 {
				continue
			}
			if at := slices.IndexFunc(used, func(u domain.Used) bool { return u.IsOf(p.ID) }); at >= 0 {
				used[at] = p.Used(used[at].Grams + grams) // butter for the dough and for the glaze
			} else {
				used = append(used, p.Used(grams))
			}
		}
	}
	return used
}

// improve makes the recipe do what people do with the dish, because they find out while they cook how it should be. The dish follows its recipe.
// It returns false when the recipe is locked or has nothing to do with it, so that only the dish can change.
func (s *Cooking) improve(ctx context.Context, session *domain.Session, change func(domain.Recipe) []domain.IngredientChange) (bool, error) {
	recipe, err := s.recipes.Get(ctx, session.RecipeID)
	if err != nil || recipe.IsLocked {
		return false, err
	}
	changes := change(recipe)
	if len(changes) == 0 {
		return false, nil
	}
	return true, s.recipes.Edit(ctx, recipe.ID, domain.RecipeChange{Ingredients: changes})
}

// Use records that a product goes into the dish, and into its recipe, unless it is only for now.
func (s *Cooking) Use(ctx context.Context, productID int64, amount float64, unit string, onlyNow bool) error {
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
		return unknownUnit(product.ProductDraft, unit)
	}
	if !onlyNow {
		done, err := s.improve(ctx, session, func(r domain.Recipe) []domain.IngredientChange {
			for _, i := range r.Ingredients {
				if per, ok := product.Grams(1, i.Unit); ok && i.IsOf(productID) { // it needs more than the recipe says
					more := domain.Tenths(i.Amount + grams/per)
					return []domain.IngredientChange{{ID: i.ID, Amount: &more}}
				}
			}
			return []domain.IngredientChange{{ProductID: &productID, Name: product.Name, Amount: &amount, Unit: unit, StoreCategory: product.Category}}
		})
		if done || err != nil {
			return err
		}
	}
	if at := slices.IndexFunc(session.Used, func(u domain.Used) bool { return u.IsOf(productID) }); at >= 0 {
		more := product.Used(session.Used[at].Grams + grams)
		more.ID = session.Used[at].ID
		return s.changed(s.repo.UpdateUsed(ctx, more))
	}
	return s.changed(s.repo.AddUsed(ctx, session.ID, product.Used(grams)))
}

// CorrectUsed changes how much of a product goes into the dish, and into its recipe, unless it is only for now.
func (s *Cooking) CorrectUsed(ctx context.Context, id int64, grams float64, onlyNow bool) error {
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
			if !onlyNow {
				if _, err := s.improve(ctx, session, func(r domain.Recipe) []domain.IngredientChange { return r.Needing(product, grams) }); err != nil {
					return err
				}
			}
		} else if u.Grams > 0 {
			u.Macros = u.Times(grams / u.Grams)
		}
		u.Grams = grams
		return s.changed(s.repo.UpdateUsed(ctx, u))
	}
	return domain.ErrNotFound
}

// RemoveUsed says that a product does not go into the dish, and not into its recipe either, unless it is only for now.
func (s *Cooking) RemoveUsed(ctx context.Context, id int64, onlyNow bool) error {
	session, err := s.session(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(session.Used, func(u domain.Used) bool { return u.ID == id })
	if at < 0 {
		return domain.ErrNotFound
	}
	if product := session.Used[at].ProductID; !onlyNow && product != nil {
		if _, err := s.improve(ctx, session, func(r domain.Recipe) (gone []domain.IngredientChange) {
			for _, i := range r.Ingredients {
				if i.IsOf(*product) {
					gone = append(gone, domain.IngredientChange{ID: i.ID, Remove: true})
				}
			}
			return gone
		}); err != nil {
			return err
		}
	}
	// The dish has followed already, unless its amount was another one.
	if err := s.repo.RemoveUsed(ctx, id); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return s.changed(nil)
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
// With a meal, the dish goes into the food diary of the people who ate it. With a name to keep it as, it becomes a new recipe.
func (s *Cooking) Finish(ctx context.Context, completed bool, meal *domain.MealLog, keepAs string) error {
	now := s.now()
	keep, err := s.asCooked(ctx, strings.TrimSpace(keepAs))
	if err != nil {
		return err
	}
	unknown, err := s.unknown(ctx)
	if err != nil {
		return err
	}
	err = s.repo.Finish(ctx, now, func(session *domain.Session) (repo.Served, error) {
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
				return repo.Served{}, err
			}
			session.Timers[i] = done
		}
		served := repo.Served{On: now.In(s.zone).Format(time.DateOnly), Keep: keep(*session)}
		served.Since = session.StartedAt.In(s.zone).Format(time.DateOnly)
		served.Unknown = slices.DeleteFunc(unknown, func(p domain.DishPart) bool {
			return p.ProductID != nil && slices.ContainsFunc(session.Used, func(u domain.Used) bool { return u.IsOf(*p.ProductID) })
		})
		if !completed || meal == nil {
			return served, nil
		}
		served.On, served.Since = meal.Date, min(served.Since, meal.Date)
		if len(session.Used) == 0 && len(served.Unknown) == 0 {
			return served, errNothingUsed
		}
		served.Eaten = split(*session, *meal)
		return served, nil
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

// unknown is what the recipe on the stove has in it although nobody can weigh it, or it is not linked to the fridge. People see no such product
// among the used ones, so it must not get lost.
func (s *Cooking) unknown(ctx context.Context) ([]domain.DishPart, error) {
	session, err := s.repo.Active(ctx)
	if err != nil || session == nil {
		return nil, err
	}
	recipe, err := s.recipes.Get(ctx, session.RecipeID)
	if err != nil {
		return nil, err
	}
	products, err := s.fridge.Products(ctx)
	return recipe.Unknown(products), err
}

// asCooked returns a function that makes a new recipe of the dish, or nothing when nobody has given it a name.
func (s *Cooking) asCooked(ctx context.Context, title string) (func(domain.Session) *domain.RecipeDraft, error) {
	if title == "" {
		return func(domain.Session) *domain.RecipeDraft { return nil }, nil
	}
	session, err := s.session(ctx)
	if err != nil {
		return nil, err
	}
	recipe, err := s.recipes.Get(ctx, session.RecipeID)
	if err != nil {
		return nil, err
	}
	products, err := s.fridge.Products(ctx)
	return func(session domain.Session) *domain.RecipeDraft {
		draft := recipe.AsCooked(session, products)
		draft.Title = title
		return &draft
	}, err
}

// split divides the dish between both people. Its calories can be unknown until now: the diary says what is missing, and people can complete it there.
func split(session domain.Session, meal domain.MealLog) []domain.MacroEntry {
	return served(session.RecipeTitle, session.Parts(), meal)
}

var errNothingUsed = fmt.Errorf("%w: add the products you used before logging the meal", domain.ErrInvalid)

// served gives both people their share of a dish.
func served(title string, parts []domain.DishPart, meal domain.MealLog) []domain.MacroEntry {
	var eaten []domain.MacroEntry
	for _, share := range []struct {
		person  string
		percent int
	}{{domain.People[0], meal.Percent}, {domain.People[1], 100 - meal.Percent}} {
		if share.percent <= 0 {
			continue
		}
		entry := domain.MacroEntry{Date: meal.Date, Person: share.person, Meal: meal.Meal, Name: title}
		entry.Serve(float64(share.percent)/100, slices.Clone(parts))
		eaten = append(eaten, entry)
	}
	return eaten
}
