package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicRecipes is published when the recipe list or a recipe changes.
const TopicRecipes = "recipes"

// Recipes manages the recipe library.
type Recipes struct {
	repo     *repo.Recipes
	products *repo.Products
	hub      *events.Hub
	now      func() time.Time
}

// NewRecipes returns a Recipes service.
func NewRecipes(r *repo.Recipes, products *repo.Products, hub *events.Hub, now func() time.Time) *Recipes {
	return &Recipes{repo: r, products: products, hub: hub, now: now}
}

// List returns all recipes, newest first.
func (s *Recipes) List(ctx context.Context) ([]domain.RecipeSummary, error) { return s.repo.List(ctx) }

// Ideas returns the recipes that fit a time limit (0 means none) and, if asked, only need what is at home.
func (s *Recipes) Ideas(ctx context.Context, maxMinutes int, fromFridge bool) ([]domain.RecipeSummary, error) {
	all, err := s.repo.List(ctx)
	return slices.DeleteFunc(all, func(r domain.RecipeSummary) bool {
		tooLong := maxMinutes > 0 && (r.EstTotalSec == 0 || r.EstTotalSec > maxMinutes*60)
		return tooLong || fromFridge && !r.FromFridge
	}), err
}

// Get returns one complete recipe.
func (s *Recipes) Get(ctx context.Context, id int64) (domain.Recipe, error) {
	recipe, err := s.repo.Get(ctx, id)
	if err != nil {
		return recipe, err
	}
	products, err := s.products.List(ctx)
	if err != nil {
		return recipe, err
	}
	recipe.Nutrition = nutrition(recipe.Ingredients, products)
	return recipe, nil
}

func nutrition(ingredients []domain.Ingredient, products []domain.Product) domain.Nutrition {
	total := domain.Nutrition{Missing: []string{}}
	var blend domain.Blend
	for _, i := range ingredients {
		if i.Amount == 0 { // "to taste"
			continue
		}
		part := partOf(i, products)
		if part == nil {
			total.Missing = append(total.Missing, i.Name)
			continue
		}
		total.Macros = total.Plus(part.Whole)
		blend.Add(part.Whole.Kcal, part.Origin)
	}
	total.Origin = blend.Origin()
	return total
}

// parts are the ingredients whose nutrition the fridge knows, as parts of a dish.
func parts(ingredients []domain.Ingredient, products []domain.Product) []domain.DishPart {
	var all []domain.DishPart
	for _, i := range ingredients {
		if part := partOf(i, products); part != nil && part.InDish > 0 {
			all = append(all, *part)
		}
	}
	return all
}

func partOf(i domain.Ingredient, products []domain.Product) *domain.DishPart {
	for _, p := range products {
		if grams, ok := p.Grams(i.Amount, i.Unit); ok && i.IsOf(p.ID) && p.HasNutrition() {
			part := domain.PartOf(p.Used(grams))
			return &part
		}
	}
	return nil
}

// Create adds a recipe to the library. It does not touch the shopping list, because nobody has planned to cook it yet.
func (s *Recipes) Create(ctx context.Context, d domain.RecipeDraft) (domain.Recipe, error) {
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" || len(d.Steps) == 0 {
		return domain.Recipe{}, fmt.Errorf("%w: a recipe needs a title and at least one step", domain.ErrInvalid)
	}
	if d.SourceType == "" {
		d.SourceType = "manual"
	}
	products, err := s.products.List(ctx)
	if err != nil {
		return domain.Recipe{}, err
	}
	for i := range d.Ingredients {
		item := &d.Ingredients[i]
		product := ingredientProduct(products, *item)
		item.ProductID = nil
		if product != nil {
			item.ProductID = &product.ID
		}
	}
	id, err := s.repo.Create(ctx, d)
	if err != nil {
		return domain.Recipe{}, err
	}
	s.hub.Publish(TopicRecipes)
	return s.Get(ctx, id)
}

// Update changes a recipe and what people decide about it. What is missing stays as it is.
func (s *Recipes) Update(ctx context.Context, id int64, c domain.RecipeChange, favorite, planned *bool) (domain.Recipe, error) {
	recipe, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	if recipe.IsDraft && (favorite != nil || planned != nil) {
		return domain.Recipe{}, fmt.Errorf("%w: %s is an improvisation. Its recipe can be planned, when it is written", domain.ErrInvalid, recipe.Title)
	}
	if !c.Empty() { // first, because the plan needs the new ingredients
		if err := s.Edit(ctx, id, c); err != nil {
			return domain.Recipe{}, err
		}
	}
	if planned != nil {
		if err := s.SetPlanned(ctx, id, *planned); err != nil {
			return domain.Recipe{}, err
		}
	}
	if favorite != nil {
		if err := s.SetFavorite(ctx, id, *favorite); err != nil {
			return domain.Recipe{}, err
		}
	}
	return s.Get(ctx, id)
}

// SetPlanned puts the ingredients that are not at home on the shopping list, or takes them off again.
func (s *Recipes) SetPlanned(ctx context.Context, id int64, planned bool) error {
	recipe, err := s.repo.Get(ctx, id)
	if err != nil || recipe.IsPlanned == planned {
		return err
	}
	if planned {
		var needs []domain.ShoppingItem
		if needs, err = s.Missing(ctx, recipe); err == nil {
			err = s.repo.Plan(ctx, id, needs)
		}
	} else {
		err = s.repo.Unplan(ctx, id)
	}
	if err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	s.hub.Publish(TopicFridge)
	return nil
}

// Missing returns the ingredients of a recipe that are not at home, or running low. When the fridge knows how much there is,
// that decides, and only the rest is missing.
func (s *Recipes) Missing(ctx context.Context, recipe domain.Recipe) ([]domain.ShoppingItem, error) {
	products, err := s.products.List(ctx)
	if err != nil {
		return nil, err
	}
	var all []domain.ShoppingItem
	for _, i := range recipe.Ingredients {
		if need := missing(products, i); need != nil {
			all = append(all, *need)
		}
	}
	return all, nil
}

// missing returns what somebody has to buy for an ingredient, or nil.
func missing(products []domain.Product, i domain.Ingredient) *domain.ShoppingItem {
	need := domain.ShoppingItem{Name: i.Name, Quantity: i.Quantity(), StoreCategory: i.StoreCategory}
	if p := ingredientProduct(products, i); p != nil { // the ingredient itself can still name a product that was deleted a moment ago
		lacking, enough := p.Lacks(i)
		if enough {
			return nil
		}
		need.ProductID, need.Quantity = &p.ID, lacking
	}
	return &need
}

// Edit changes a recipe. A dish that is being cooked and the shopping list of a planned one follow. What was eaten stays as it is in the diary.
func (s *Recipes) Edit(ctx context.Context, id int64, c domain.RecipeChange) error {
	return s.edited(ctx, func(products []domain.Product) error {
		return s.repo.Edit(ctx, id, s.now(), func(r domain.Recipe) (domain.Recipe, error) {
			after, err := r.Changed(c)
			for i := range after.Ingredients {
				item := &after.Ingredients[i]
				if known := slices.ContainsFunc(products, func(p domain.Product) bool { return item.ProductID != nil && p.ID == *item.ProductID }); known {
					continue
				}
				item.ProductID = nil
				if p := ingredientProduct(products, *item); p != nil {
					item.ProductID = &p.ID
				}
			}
			return after, err
		}, effects(products))
	})
}

// Replace changes everything that a recipe says, in one change that people can take back.
func (s *Recipes) Replace(ctx context.Context, id int64, d domain.RecipeDraft) error {
	recipe, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	c := domain.RecipeChange{Title: d.Title, Servings: d.Servings, EstTotalSec: &d.EstTotalSec}
	for _, i := range recipe.Ingredients {
		c.Ingredients = append(c.Ingredients, domain.IngredientChange{ID: i.ID, Remove: true})
	}
	for _, i := range d.Ingredients {
		c.Ingredients = append(c.Ingredients, domain.IngredientChange{ProductID: i.ProductID, Name: i.Name, Amount: &i.Amount, Unit: i.Unit, StoreCategory: i.StoreCategory})
	}
	for _, step := range recipe.Steps {
		c.Steps = append(c.Steps, domain.StepChange{ID: step.ID, Remove: true})
	}
	for _, step := range d.Steps {
		c.Steps = append(c.Steps, domain.StepChange{Title: step.Title, Text: &step.Text, EstTimerSec: &step.EstTimerSec})
	}
	return s.Edit(ctx, id, c)
}

// Undo takes the last change of a recipe back, with everything that followed from it.
func (s *Recipes) Undo(ctx context.Context, id int64) error {
	return s.edited(ctx, func(products []domain.Product) error { return s.repo.Undo(ctx, id, s.now(), effects(products)) })
}

// Redo brings back what Undo took away last.
func (s *Recipes) Redo(ctx context.Context, id int64) error {
	return s.edited(ctx, func(products []domain.Product) error { return s.repo.Redo(ctx, id, s.now(), effects(products)) })
}

func (s *Recipes) edited(ctx context.Context, edit func([]domain.Product) error) error {
	products, err := s.products.List(ctx)
	if err != nil {
		return err
	}
	if err := edit(products); err != nil {
		return err
	}
	for _, topic := range []string{TopicRecipes, TopicFridge, TopicCooking, TopicMacros} { // the diary follows an improvisation
		s.hub.Publish(topic)
	}
	return nil
}

// effects compares what is needed before and after a change, so that only the difference changes on the shopping list.
func effects(products []domain.Product) func(before, after domain.Recipe, session *domain.Session) repo.RecipeEffects {
	return func(before, after domain.Recipe, session *domain.Session) repo.RecipeEffects {
		if session != nil {
			session.Follow(before, after, products)
		}
		var e repo.RecipeEffects
		needed := map[int64]*domain.ShoppingItem{}
		for _, i := range before.Ingredients {
			needed[i.ID] = missing(products, i)
		}
		for _, i := range after.Ingredients {
			was, is := needed[i.ID], missing(products, i)
			switch {
			case is == nil:
				continue // what is still in needed goes off the list
			case was == nil:
				e.Buy = append(e.Buy, *is)
			case was.Name != is.Name:
				e.Buy, e.Drop = append(e.Buy, *is), append(e.Drop, was.Name)
			case was.Quantity != is.Quantity:
				e.Adjust = append(e.Adjust, *is)
			}
			delete(needed, i.ID)
		}
		for _, i := range before.Ingredients {
			if was := needed[i.ID]; was != nil {
				e.Drop = append(e.Drop, was.Name)
			}
		}
		return e
	}
}

// SetLocked closes the lock of a recipe, which then stays as it is, or opens it.
func (s *Recipes) SetLocked(ctx context.Context, id int64, locked bool) error {
	if err := s.repo.SetLocked(ctx, id, locked); err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	return nil
}

// ingredientProduct finds the fridge product of an ingredient. Its name can be in another language.
func ingredientProduct(products []domain.Product, i domain.Ingredient) *domain.Product {
	if i.ProductID != nil {
		if at := slices.IndexFunc(products, func(p domain.Product) bool { return p.ID == *i.ProductID }); at >= 0 {
			return &products[at]
		}
	}
	if p := findProduct(products, i.Name); p != nil {
		return p
	}
	if at := slices.IndexFunc(products, func(p domain.Product) bool { return domain.Fulfils(p.Name, i.Name) }); at >= 0 {
		return &products[at]
	}
	return nil
}

// SetFavorite marks or unmarks a favorite.
func (s *Recipes) SetFavorite(ctx context.Context, id int64, favorite bool) error {
	if err := s.repo.SetFavorite(ctx, id, favorite); err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	return nil
}

// Delete removes a recipe and what is still open for it on the shopping list, unless it is locked or being cooked right now.
func (s *Recipes) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	s.hub.Publish(TopicFridge)
	return nil
}
