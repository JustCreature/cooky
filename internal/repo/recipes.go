package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// The last two columns are true when an ingredient adds calories that the fridge knows or that are estimated (the same rules as
// Ingredient.used in the domain), and when every ingredient with an amount is at home. "To taste" lines do not count.
// atHome is the same rule as ProductDraft.Lacks: a known quantity decides, otherwise the level does. What nobody can convert is NULL.
const atHome = `coalesce(p.quantity >= round(CASE i.unit WHEN p.default_unit THEN i.amount WHEN 'pack' THEN i.amount * p.package_quantity ELSE
	i.amount * CASE i.unit WHEN 'tbsp' THEN 15 WHEN 'tsp' THEN 5 WHEN 'pcs' THEN p.grams_per_piece ELSE 1 END
	/ CASE p.default_unit WHEN 'pcs' THEN p.grams_per_piece ELSE 1 END END, 2), p.stock_status = 'have')`

const summaryColumns = `id, title, is_planned, is_cooked, is_favorite, is_locked, is_draft, servings, est_total_sec, last_actual_sec,
	EXISTS (SELECT 1 FROM recipe_ingredients i JOIN fridge_products p ON p.id = i.product_id
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND p.source <> 'shopping' AND p.kcal_100g > 0
		AND CASE i.unit WHEN 'pcs' THEN p.grams_per_piece WHEN 'pack' THEN p.package_quantity ELSE 1 END IS NOT NULL)
	OR EXISTS (SELECT 1 FROM recipe_ingredients i JOIN food_estimates e ON e.name = i.name
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND i.product_id IS NULL AND e.kcal_100g > 0
		AND CASE i.unit WHEN 'pcs' THEN e.piece_grams WHEN 'pack' THEN e.package_grams ELSE 1 END > 0),
	EXISTS (SELECT 1 FROM recipe_ingredients i WHERE i.recipe_id = recipes.id AND i.amount > 0)
	AND NOT EXISTS (SELECT 1 FROM recipe_ingredients i LEFT JOIN fridge_products p ON p.id = i.product_id
		WHERE i.recipe_id = recipes.id AND i.amount > 0 AND NOT coalesce(` + atHome + `, 0))`

// Recipes stores recipes and their ingredients.
type Recipes struct{ db *sql.DB }

// NewRecipes returns a Recipes repo.
func NewRecipes(db *sql.DB) *Recipes { return &Recipes{db: db} }

func summaryFields(r *domain.RecipeSummary) []any {
	return []any{
		&r.ID, &r.Title, &r.IsPlanned, &r.IsCooked, &r.IsFavorite, &r.IsLocked, &r.IsDraft, &r.Servings, &r.EstTotalSec, &r.LastActualSec, &r.HasNutrition, &r.FromFridge,
	}
}

// List returns all recipes, newest first.
func (r *Recipes) List(ctx context.Context) ([]domain.RecipeSummary, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.RecipeSummary, error) {
		var s domain.RecipeSummary
		return s, rows.Scan(summaryFields(&s)...)
	}, "SELECT "+summaryColumns+" FROM recipes WHERE is_draft = 0 ORDER BY id DESC")
}

// Get returns one recipe with its steps and ingredients.
func (r *Recipes) Get(ctx context.Context, id int64) (domain.Recipe, error) {
	return getRecipe(ctx, r.db, id)
}

// getRecipe is Get for use inside a transaction.
func getRecipe(ctx context.Context, q querier, id int64) (domain.Recipe, error) {
	var (
		recipe domain.Recipe
		steps  string
	)
	err := q.QueryRowContext(ctx, "SELECT "+summaryColumns+
		`, coalesce(source_url, ''), coalesce(source_type, ''), steps_json,
			EXISTS (SELECT 1 FROM recipe_versions v WHERE v.recipe_id = recipes.id AND NOT v.is_undone),
			EXISTS (SELECT 1 FROM recipe_versions v WHERE v.recipe_id = recipes.id AND v.is_undone)
		FROM recipes WHERE id = ?`, id).
		Scan(append(summaryFields(&recipe.RecipeSummary), &recipe.SourceURL, &recipe.SourceType, &steps, &recipe.CanUndo, &recipe.CanRedo)...)
	if errors.Is(err, sql.ErrNoRows) {
		return recipe, domain.ErrNotFound
	}
	if err != nil {
		return recipe, fmt.Errorf("read recipe: %w", err)
	}
	if err := json.Unmarshal([]byte(steps), &recipe.Steps); err != nil {
		return recipe, fmt.Errorf("read steps of recipe %d: %w", id, err)
	}
	for i := range recipe.Steps {
		if s := &recipe.Steps[i]; s.ID == 0 { // from the time before steps had one
			s.ID = int64(s.StepNum)
		}
	}
	recipe.Ingredients, err = collect(ctx, q, func(rows *sql.Rows) (domain.Ingredient, error) {
		var i domain.Ingredient
		return i, rows.Scan(&i.ID, &i.ProductID, &i.Name, &i.Amount, &i.Unit, &i.StoreCategory)
	}, "SELECT id, product_id, name, amount, unit, store_category FROM recipe_ingredients WHERE recipe_id = ? ORDER BY id", id)
	if err != nil {
		return recipe, err
	}
	return recipe, suppose(ctx, q, recipe.Ingredients)
}

// Create stores a recipe with its ingredients and returns the new id.
func (r *Recipes) Create(ctx context.Context, d domain.RecipeDraft) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := insertRecipe(ctx, tx, d)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func insertRecipe(ctx context.Context, tx *sql.Tx, d domain.RecipeDraft) (int64, error) {
	for i := range d.Steps {
		d.Steps[i].StepNum, d.Steps[i].ID = i+1, int64(i+1)
	}
	steps, err := json.Marshal(d.Steps)
	if err != nil {
		return 0, fmt.Errorf("encode steps: %w", err)
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO recipes (title, source_url, source_type, servings, est_total_sec, steps_json)
		VALUES (?, nullif(?, ''), ?, ?, ?, ?) RETURNING id`,
		d.Title, d.SourceURL, d.SourceType, d.Servings, d.EstTotalSec, string(steps)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create recipe: %w", err)
	}
	for _, i := range d.Ingredients {
		i.ID = 0
		if err := saveIngredient(ctx, tx, id, i); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// saveIngredient adds an ingredient without an id, and changes or brings back one with an id.
func saveIngredient(ctx context.Context, tx *sql.Tx, recipeID int64, i domain.Ingredient) error {
	// A product can have been deleted since a version of the recipe was stored.
	if _, err := tx.ExecContext(ctx, `INSERT INTO recipe_ingredients (id, recipe_id, product_id, name, amount, unit, store_category)
		VALUES (nullif(?, 0), ?, (SELECT id FROM fridge_products WHERE id = ?), ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET product_id = excluded.product_id, name = excluded.name, amount = excluded.amount,
			unit = excluded.unit, store_category = excluded.store_category`,
		i.ID, recipeID, i.ProductID, i.Name, i.Amount, i.Unit, i.StoreCategory); err != nil {
		return fmt.Errorf("save ingredient: %w", err)
	}
	return nil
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

// SetLocked closes or opens the lock of a recipe.
func (r *Recipes) SetLocked(ctx context.Context, id int64, locked bool) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE recipes SET is_locked = ? WHERE id = ?", locked, id))
}

// Delete removes a recipe, its ingredients, its open shopping items and its cooking history, unless it is locked or being cooked right now.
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
	recipe, err := getRecipe(ctx, tx, id)
	if err != nil {
		return err
	}
	if recipe.IsLocked {
		return errLocked(recipe)
	}
	if recipe.IsDraft {
		return fmt.Errorf("%w: %s is an improvisation. People delete it on its page", domain.ErrConflict, recipe.Title)
	}
	if err := unplan(ctx, tx, id); err != nil {
		return err
	}
	if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM recipes WHERE id = ?", id)); err != nil {
		return err
	}
	return tx.Commit()
}
