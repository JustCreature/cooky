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
// atHome is the same rule as ProductDraft.Lacks: a known quantity decides, otherwise the level does.
const atHome = `(CASE WHEN p.quantity IS NOT NULL AND (p.grams_per_piece IS NOT NULL OR (i.unit <> 'pcs' AND p.default_unit <> 'pcs') OR i.unit = p.default_unit)
	THEN p.quantity >= round(CASE WHEN i.unit = p.default_unit THEN i.amount ELSE
		i.amount * CASE i.unit WHEN 'tbsp' THEN 15 WHEN 'tsp' THEN 5 WHEN 'pcs' THEN p.grams_per_piece ELSE 1 END
		/ CASE p.default_unit WHEN 'pcs' THEN p.grams_per_piece ELSE 1 END END, 2)
	ELSE p.stock_status = 'have' END)`

const summaryColumns = `id, title, is_planned, is_cooked, is_favorite, servings, est_total_sec, last_actual_sec,
	EXISTS (SELECT 1 FROM recipe_ingredients i JOIN fridge_products p ON p.id = i.product_id
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND p.source <> 'shopping' AND p.kcal_100g > 0
		AND (i.unit <> 'pcs' OR p.grams_per_piece IS NOT NULL)),
	EXISTS (SELECT 1 FROM recipe_ingredients i WHERE i.recipe_id = recipes.id AND i.amount > 0)
	AND NOT EXISTS (SELECT 1 FROM recipe_ingredients i LEFT JOIN fridge_products p ON p.id = i.product_id
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND NOT coalesce(` + atHome + `, 0))`

// Recipes stores recipes and their ingredients.
type Recipes struct{ db *sql.DB }

// NewRecipes returns a Recipes repo.
func NewRecipes(db *sql.DB) *Recipes { return &Recipes{db: db} }

func summaryFields(r *domain.RecipeSummary) []any {
	return []any{
		&r.ID, &r.Title, &r.IsPlanned, &r.IsCooked, &r.IsFavorite, &r.Servings, &r.EstTotalSec, &r.LastActualSec, &r.HasNutrition, &r.FromFridge,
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

// Create stores a recipe with its ingredients and returns the new id.
func (r *Recipes) Create(ctx context.Context, d domain.RecipeDraft) (int64, error) {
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
	return id, tx.Commit()
}

// Plan marks a recipe as planned and puts what it needs on the shopping list, unless it was already planned.
func (r *Recipes) Plan(ctx context.Context, id int64, needs []domain.ShoppingItem) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	err = mustAffect(tx.ExecContext(ctx, "UPDATE recipes SET is_planned = 1 WHERE id = ? AND is_planned = 0", id))
	if errors.Is(err, domain.ErrNotFound) {
		return nil // somebody else was faster
	}
	if err != nil {
		return err
	}
	for _, i := range needs {
		i.RecipeID = &id
		if _, err := insertShopping(ctx, tx, i); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Unplan takes a recipe off the plan, and what is still open for it off the shopping list.
func (r *Recipes) Unplan(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := unplan(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// unplan keeps what was bought on the list, but no longer for this recipe. So only planned recipes have shopping items.
func unplan(ctx context.Context, tx *sql.Tx, id int64) error {
	for _, change := range []string{
		"DELETE FROM shopping_items WHERE recipe_id = ? AND is_bought = 0",
		"UPDATE shopping_items SET recipe_id = NULL WHERE recipe_id = ?",
		"UPDATE recipes SET is_planned = 0 WHERE id = ?",
	} {
		if _, err := tx.ExecContext(ctx, change, id); err != nil {
			return fmt.Errorf("take recipe off the plan: %w", err)
		}
	}
	return nil
}

// SetFavorite marks or unmarks a favorite.
func (r *Recipes) SetFavorite(ctx context.Context, id int64, favorite bool) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE recipes SET is_favorite = ? WHERE id = ?", favorite, id))
}

// Delete removes a recipe, its ingredients, its open shopping items and its cooking history, unless it is being cooked right now.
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
	if err := unplan(ctx, tx, id); err != nil {
		return err
	}
	if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM recipes WHERE id = ?", id)); err != nil {
		return err
	}
	return tx.Commit()
}
