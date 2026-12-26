package service

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicMacros is published when the food diary or a goal changes.
const TopicMacros = "macros"

// Macros manages the food diary of both people.
type Macros struct {
	repo     *repo.Macros
	products *repo.Products
	recipes  *Recipes
	hub      *events.Hub
}

// NewMacros returns a Macros service.
func NewMacros(r *repo.Macros, products *repo.Products, recipes *Recipes, hub *events.Hub) *Macros {
	return &Macros{repo: r, products: products, recipes: recipes, hub: hub}
}

// Profiles returns both people with their goals.
func (s *Macros) Profiles(ctx context.Context) ([]domain.Profile, error) { return s.repo.Profiles(ctx) }

// SaveProfile changes the name and goals of a person.
func (s *Macros) SaveProfile(ctx context.Context, p domain.Profile) error {
	p.DisplayName = strings.TrimSpace(p.DisplayName)
	if p.DisplayName == "" || p.Goals.Kcal < 1 {
		return fmt.Errorf("%w: a name and a calorie goal are required", domain.ErrInvalid)
	}
	return s.changed(s.repo.SaveProfile(ctx, p))
}

// Day returns what the household ate on a day.
func (s *Macros) Day(ctx context.Context, date string) ([]domain.MacroEntry, error) {
	return s.repo.Day(ctx, date)
}

// Totals returns the sums of each day in a period of at most a year.
func (s *Macros) Totals(ctx context.Context, from, to string) ([]domain.DayTotal, error) {
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, fmt.Errorf("%w: from is not a date", domain.ErrInvalid)
	}
	last, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return nil, fmt.Errorf("%w: to is not a date", domain.ErrInvalid)
	}
	if last.Before(first) || last.Sub(first) > 366*24*time.Hour {
		return nil, fmt.Errorf("%w: ask for at most one year", domain.ErrInvalid)
	}
	return s.repo.Totals(ctx, from, to)
}

// Log adds food to the diary.
func (s *Macros) Log(ctx context.Context, n domain.NewEntry) error {
	entry := domain.MacroEntry{Date: n.Date, Person: n.Person, Meal: n.Meal}
	var err error
	switch {
	case n.ProductID != 0:
		err = s.fromProduct(ctx, &entry, n)
	case n.RecipeID != 0:
		err = s.fromRecipe(ctx, &entry, n)
	default:
		entry.Name = strings.TrimSpace(n.Name)
		if n.Source == domain.SourceEstimate && n.Confidence == nil {
			return fmt.Errorf("%w: an estimate needs a confidence from 0 to 100", domain.ErrInvalid)
		}
		if entry.Name == "" || n.Macros == nil {
			return fmt.Errorf("%w: choose a product or a recipe, or enter a name and calories", domain.ErrInvalid)
		}
		entry.Macros, entry.Origin = *n.Macros, domain.Origin{Source: n.Source, Confidence: n.Confidence}.Settled()
	}
	if err != nil {
		return err
	}
	return s.changed(s.repo.Add(ctx, entry))
}

func (s *Macros) fromProduct(ctx context.Context, entry *domain.MacroEntry, n domain.NewEntry) error {
	product, err := s.products.Get(ctx, n.ProductID)
	if err != nil {
		return err
	}
	if n.Amount <= 0 {
		return fmt.Errorf("%w: how much did you eat?", domain.ErrInvalid)
	}
	if !product.HasNutrition() {
		return fmt.Errorf("%w: add the nutrition of %s in the fridge first", domain.ErrInvalid, product.Name)
	}
	grams, ok := product.Grams(n.Amount, n.Unit)
	if !ok {
		return fmt.Errorf("%w: enter the weight of one piece of %s in the fridge first", domain.ErrInvalid, product.Name)
	}
	entry.Name, entry.ProductID = product.Name, &product.ID
	entry.Amount, entry.Macros, entry.Origin = number(n.Amount)+" "+n.Unit, product.In(grams), product.Origin
	return nil
}

func (s *Macros) fromRecipe(ctx context.Context, entry *domain.MacroEntry, n domain.NewEntry) error {
	recipe, err := s.recipes.Get(ctx, n.RecipeID)
	if err != nil {
		return err
	}
	if n.Percent <= 0 {
		return fmt.Errorf("%w: how much of the dish did you eat?", domain.ErrInvalid)
	}
	if recipe.Nutrition.Kcal == 0 {
		return fmt.Errorf("%w: the fridge does not know the nutrition of any ingredient of %s", domain.ErrInvalid, recipe.Title)
	}
	entry.Name, entry.Amount = recipe.Title, number(n.Percent)+"%"
	entry.Macros, entry.Origin = recipe.Nutrition.Times(n.Percent/100), recipe.Nutrition.Origin
	return nil
}

// Correct changes a diary entry. Whoever types other values knows better than any database.
func (s *Macros) Correct(ctx context.Context, id int64, c domain.EntryChange) error {
	entry, err := s.repo.Entry(ctx, id)
	if err != nil {
		return err
	}
	entry.Date, entry.Person = cmp.Or(c.Date, entry.Date), cmp.Or(c.Person, entry.Person)
	entry.Meal, entry.Name = cmp.Or(c.Meal, entry.Meal), cmp.Or(strings.TrimSpace(c.Name), entry.Name)
	if c.Amount != nil {
		entry.Amount = strings.TrimSpace(*c.Amount)
	}
	if c.Macros != nil && *c.Macros != entry.Macros {
		entry.Macros, entry.Origin = *c.Macros, domain.From(domain.SourceManual, 100)
	}
	return s.changed(s.repo.Update(ctx, entry))
}

// Remove deletes a diary entry.
func (s *Macros) Remove(ctx context.Context, id int64) error {
	return s.changed(s.repo.Delete(ctx, id))
}

func (s *Macros) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicMacros)
	}
	return err
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
