package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicRecipes is published when the recipe list or a recipe changes.
const TopicRecipes = "recipes"

// Recipes manages the recipe library.
type Recipes struct {
	repo    *repo.Recipes
	cooking *repo.Cooking
	hub     *events.Hub
}

// NewRecipes returns a Recipes service.
func NewRecipes(r *repo.Recipes, cooking *repo.Cooking, hub *events.Hub) *Recipes {
	return &Recipes{repo: r, cooking: cooking, hub: hub}
}

// List returns all recipes, newest first.
func (s *Recipes) List(ctx context.Context) ([]domain.RecipeSummary, error) { return s.repo.List(ctx) }

// Get returns one complete recipe.
func (s *Recipes) Get(ctx context.Context, id int64) (domain.Recipe, error) {
	return s.repo.Get(ctx, id)
}

// Create adds a recipe to the library.
func (s *Recipes) Create(ctx context.Context, d domain.RecipeDraft) (domain.Recipe, error) {
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" || len(d.Steps) == 0 {
		return domain.Recipe{}, fmt.Errorf("%w: a recipe needs a title and at least one step", domain.ErrInvalid)
	}
	if d.SourceType == "" {
		d.SourceType = "manual"
	}
	for i := range d.Steps {
		d.Steps[i].StepNum = i + 1
	}
	id, err := s.repo.Create(ctx, d)
	if err != nil {
		return domain.Recipe{}, err
	}
	s.hub.Publish(TopicRecipes)
	return s.repo.Get(ctx, id)
}

// SetFavorite marks or unmarks a favorite.
func (s *Recipes) SetFavorite(ctx context.Context, id int64, favorite bool) error {
	if err := s.repo.SetFavorite(ctx, id, favorite); err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	return nil
}

// Delete removes a recipe, unless it is being cooked right now.
func (s *Recipes) Delete(ctx context.Context, id int64) error {
	active, err := s.cooking.Active(ctx)
	if err != nil {
		return err
	}
	if active != nil && active.RecipeID == id {
		return fmt.Errorf("%w: finish cooking this recipe first", domain.ErrConflict)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	return nil
}
