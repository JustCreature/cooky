package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// The last two columns are true when an ingredient adds calories that the fridge knows (the same rules as nutrition()
// in the service), and when every ingredient with an amount is at home. "To taste" lines do not count.
const summaryColumns = `id, title, status, is_favorite, servings, est_total_sec, last_actual_sec,
	EXISTS (SELECT 1 FROM recipe_ingredients i JOIN fridge_products p ON p.id = i.product_id
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND p.source <> 'shopping' AND p.kcal_100g > 0
		AND (i.unit <> 'pcs' OR p.grams_per_piece IS NOT NULL)),
	EXISTS (SELECT 1 FROM recipe_ingredients i WHERE i.recipe_id = recipes.id AND i.amount > 0)
	AND NOT EXISTS (SELECT 1 FROM recipe_ingredients i LEFT JOIN fridge_products p ON p.id = i.product_id
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND coalesce(p.stock_status, 'out') <> 'have')`

// Recipes stores recipes and their ingredients.
type Recipes struct{ db *sql.DB }

// NewRecipes returns a Recipes repo.
func NewRecipes(db *sql.DB) *Recipes { return &Recipes{db: db} }

func summaryFields(r *domain.RecipeSummary) []any {
	return []any{
		&r.ID, &r.Title, &r.Status, &r.IsFavorite, &r.Servings, &r.EstTotalSec, &r.LastActualSec, &r.HasNutrition, &r.FromFridge,
	}
}

// List returns all recipes, newest first.
func (r *Recipes) List(ctx context.Context) ([]domain.RecipeSummary, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.RecipeSummary, error) {
		var s domain.RecipeSummary
		return s, rows.Scan(summaryFields(&s)...)
	}, "SELECT "+summaryColumns+" FROM recipes ORDER BY id DESC")
}

// Get returns one recipe with its steps and ingredients.
func (r *Recipes) Get(ctx context.Context, id int64) (domain.Recipe, error) {
	var (
		recipe domain.Recipe
		steps  string
	)
	err := r.db.QueryRowContext(ctx, "SELECT "+summaryColumns+
		", coalesce(source_url, ''), coalesce(source_type, ''), steps_json FROM recipes WHERE id = ?", id).
		Scan(append(summaryFields(&recipe.RecipeSummary), &recipe.SourceURL, &recipe.SourceType, &steps)...)
	if errors.Is(err, sql.ErrNoRows) {
		return recipe, domain.ErrNotFound
	}
	if err != nil {
		return recipe, fmt.Errorf("read recipe: %w", err)
	}
	if err := json.Unmarshal([]byte(steps), &recipe.Steps); err != nil {
		return recipe, fmt.Errorf("read steps of recipe %d: %w", id, err)
	}
	recipe.Ingredients, err = collect(ctx, r.db, func(rows *sql.Rows) (domain.Ingredient, error) {
		var i domain.Ingredient
		return i, rows.Scan(&i.ProductID, &i.Name, &i.Amount, &i.Unit, &i.StoreCategory)
	}, "SELECT product_id, name, amount, unit, store_category FROM recipe_ingredients WHERE recipe_id = ? ORDER BY id", id)
	return recipe, err
}

// Create stores a recipe with its ingredients and shopping items and returns the new id.
func (r *Recipes) Create(ctx context.Context, d domain.RecipeDraft, shopping []domain.ShoppingItem) (int64, error) {
	steps, err := json.Marshal(d.Steps)
	if err != nil {
		return 0, fmt.Errorf("encode steps: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO recipes (title, source_url, source_type, servings, est_total_sec, steps_json)
		VALUES (?, nullif(?, ''), ?, ?, ?, ?) RETURNING id`,
		d.Title, d.SourceURL, d.SourceType, d.Servings, d.EstTotalSec, string(steps)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create recipe: %w", err)
	}
	for _, i := range d.Ingredients {
		if _, err := tx.ExecContext(ctx, `INSERT INTO recipe_ingredients (recipe_id, product_id, name, amount, unit, store_category)
			VALUES (?, ?, ?, ?, ?, ?)`, id, i.ProductID, i.Name, i.Amount, i.Unit, i.StoreCategory); err != nil {
			return 0, fmt.Errorf("create ingredient: %w", err)
		}
	}
	for _, i := range shopping {
		i.RecipeID = &id
		if _, err := insertShopping(ctx, tx, i); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// SetFavorite marks or unmarks a favorite.
func (r *Recipes) SetFavorite(ctx context.Context, id int64, favorite bool) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE recipes SET is_favorite = ? WHERE id = ?", favorite, id))
}

// Delete removes a recipe, its ingredients and its cooking history, unless it is being cooked right now.
func (r *Recipes) Delete(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	active, err := activeSession(ctx, tx)
	if err != nil {
		return err
	}
	if active != nil && active.RecipeID == id {
		return fmt.Errorf("%w: finish cooking this recipe first", domain.ErrConflict)
	}
	if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM recipes WHERE id = ?", id)); err != nil {
		return err
	}
	return tx.Commit()
}
