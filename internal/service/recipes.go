package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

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
}

// NewRecipes returns a Recipes service.
func NewRecipes(r *repo.Recipes, products *repo.Products, hub *events.Hub) *Recipes {
	return &Recipes{repo: r, products: products, hub: hub}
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
	known := make(map[int64]domain.Product, len(products))
	for _, p := range products {
		known[p.ID] = p
	}
	total := domain.Nutrition{Missing: []string{}}
	var blend domain.Blend
	for _, i := range ingredients {
		if i.Amount == 0 { // "to taste"
			continue
		}
		var product domain.Product
		if i.ProductID != nil {
			product = known[*i.ProductID]
		}
		grams, ok := product.Grams(i.Amount, i.Unit)
		if !ok || !product.HasNutrition() {
			total.Missing = append(total.Missing, i.Name)
			continue
		}
		part := product.In(grams)
		total.Macros = total.Plus(part)
		blend.Add(part.Kcal, product.Origin)
	}
	total.Origin = blend.Origin()
	return total
}

// Create adds a recipe to the library.
func (s *Recipes) Create(ctx context.Context, d domain.RecipeDraft) (domain.Recipe, error) {
	return s.create(ctx, d, false)
}

// CreateWithShopping adds a recipe and puts the ingredients that are not in the kitchen on the shopping list.
func (s *Recipes) CreateWithShopping(ctx context.Context, d domain.RecipeDraft) (domain.Recipe, error) {
	return s.create(ctx, d, true)
}

func (s *Recipes) create(ctx context.Context, d domain.RecipeDraft, shop bool) (domain.Recipe, error) {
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
	products, err := s.products.List(ctx)
	if err != nil {
		return domain.Recipe{}, err
	}
	var shopping []domain.ShoppingItem
	for i := range d.Ingredients {
		item := &d.Ingredients[i]
		product := ingredientProduct(products, *item)
		item.ProductID = nil
		if product != nil {
			item.ProductID = &product.ID
		}
		if shop && (product == nil || product.StockStatus != domain.StockHave) {
			shopping = append(shopping, domain.ShoppingItem{
				ProductID: item.ProductID, Name: item.Name, Quantity: item.Quantity(), StoreCategory: item.StoreCategory,
			})
		}
	}
	id, err := s.repo.Create(ctx, d, shopping)
	if err != nil {
		return domain.Recipe{}, err
	}
	s.hub.Publish(TopicRecipes)
	if len(shopping) > 0 {
		s.hub.Publish(TopicFridge)
	}
	return s.Get(ctx, id)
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

// Delete removes a recipe, unless it is being cooked right now.
func (s *Recipes) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.hub.Publish(TopicRecipes)
	return nil
}
