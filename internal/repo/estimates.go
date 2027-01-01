package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// Estimates stores what food usually has that the fridge does not know.
type Estimates struct{ db *sql.DB }

// NewEstimates returns an Estimates repo.
func NewEstimates(db *sql.DB) *Estimates { return &Estimates{db: db} }

// unknownPart is true for a part of a dish that nobody knows, and that the fridge cannot explain.
const unknownPart = "missing IN ('product', 'nutrition') AND product_id IS NULL"

// Wanted returns food that has no calories yet: ingredients that are not in the fridge, or of which nobody knows what one weighs, and what was in
// dishes of the diary. The newest ingredients come first: somebody is probably looking at them.
func (r *Estimates) Wanted(ctx context.Context, most int) ([]string, error) {
	return collect(ctx, r.db, scanText, `SELECT w.name FROM (
			SELECT i.name, i.id AS newest FROM recipe_ingredients i LEFT JOIN fridge_products p ON p.id = i.product_id
				WHERE p.id IS NULL OR i.unit = 'pcs' AND p.grams_per_piece IS NULL OR i.unit = 'pack' AND p.package_quantity IS NULL
			UNION ALL SELECT name, 0 FROM dish_parts WHERE `+unknownPart+`) w
		WHERE NOT EXISTS (SELECT 1 FROM food_estimates e WHERE e.name = w.name) GROUP BY lower(w.name) ORDER BY max(w.newest) DESC LIMIT ?`, most)
}

// WithoutNutrition returns products of the fridge whose calories nobody has entered, such as something that was only checked off on the shopping list.
func (r *Estimates) WithoutNutrition(ctx context.Context, most int) ([]domain.Product, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Product, error) {
		var p domain.Product
		return p, rows.Scan(productFields(&p)...)
	}, "SELECT "+productColumns+" FROM fridge_products WHERE source = 'shopping' ORDER BY id DESC LIMIT ?", most)
}

func scanText(rows *sql.Rows) (text string, err error) { return text, rows.Scan(&text) }

// All returns everything that was estimated.
func (r *Estimates) All(ctx context.Context) ([]domain.Estimate, error) {
	return collect(ctx, r.db, scanEstimate, "SELECT "+estimateColumns+" FROM food_estimates ORDER BY name")
}

// Correct stores values that a person knows better. Recipes have them at once.
func (r *Estimates) Correct(ctx context.Context, e domain.Estimate) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE food_estimates SET kcal_100g = ?, protein_100g = ?, fat_100g = ?, carbs_100g = ?, fiber_100g = ?, piece_grams = ?, package_grams = ?, confidence = ? WHERE name = ?`,
		e.Kcal, e.Protein, e.Fat, e.Carbs, e.Fiber, e.Piece, e.Package, e.Confidence, e.Name))
}

const estimateColumns = "name, kcal_100g, protein_100g, fat_100g, carbs_100g, fiber_100g, piece_grams, package_grams, confidence"

func scanEstimate(rows *sql.Rows) (e domain.Estimate, err error) {
	return e, rows.Scan(&e.Name, &e.Kcal, &e.Protein, &e.Fat, &e.Carbs, &e.Fiber, &e.Piece, &e.Package, &e.Confidence)
}

// Learn stores estimates. Dishes that were eaten without these calories get them, and so does the dish on the stove.
func (r *Estimates) Learn(ctx context.Context, all []domain.Estimate) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	session, err := activeSession(ctx, tx)
	if err != nil {
		return err
	}
	var before domain.Recipe
	if session != nil {
		if before, err = getRecipe(ctx, tx, session.RecipeID); err != nil {
			return err
		}
	}
	for _, e := range all {
		if _, err := tx.ExecContext(ctx, `INSERT INTO food_estimates (`+estimateColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (name) DO NOTHING`, e.Name, e.Kcal, e.Protein, e.Fat, e.Carbs, e.Fiber, e.Piece, e.Package, e.Confidence); err != nil {
			return fmt.Errorf("store estimate: %w", err)
		}
	}
	if session != nil {
		after, err := getRecipe(ctx, tx, session.RecipeID)
		if err != nil {
			return err
		}
		products, err := allProducts(ctx, tx)
		if err != nil {
			return err
		}
		session.Follow(before, after, products)
		if err := follow(ctx, tx, session); err != nil {
			return err
		}
	}
	dishes, err := collect(ctx, tx, func(rows *sql.Rows) (id int64, err error) { return id, rows.Scan(&id) },
		"SELECT DISTINCT dish_id FROM dish_parts WHERE "+unknownPart)
	if err != nil {
		return err
	}
	for _, dish := range dishes {
		if err := supposeParts(ctx, tx, dish, all); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func supposeParts(ctx context.Context, tx *sql.Tx, dish int64, all []domain.Estimate) error {
	parts, err := dishParts(ctx, tx, dish, 0)
	if err != nil {
		return err
	}
	some := false
	for _, p := range parts {
		at := slices.IndexFunc(all, func(e domain.Estimate) bool { return strings.EqualFold(e.Name, p.Name) })
		if at < 0 || !p.Suppose(all[at]) {
			continue
		}
		if err := savePart(ctx, tx, p); err != nil {
			return err
		}
		some = true
	}
	if !some {
		return nil
	}
	return serveAgain(ctx, tx, dish)
}

// suppose gives the ingredients what is known about such food without the fridge.
func suppose(ctx context.Context, q querier, ingredients []domain.Ingredient) error {
	names := make([]string, len(ingredients))
	for i, item := range ingredients {
		names[i] = item.Name
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return fmt.Errorf("encode names: %w", err)
	}
	all, err := collect(ctx, q, scanEstimate, "SELECT "+estimateColumns+" FROM food_estimates WHERE name IN (SELECT value FROM json_each(?))", string(raw))
	if err != nil {
		return err
	}
	for i := range ingredients {
		ingredients[i].Estimate = nil // it was perhaps of another name
		if at := slices.IndexFunc(all, func(e domain.Estimate) bool { return strings.EqualFold(e.Name, ingredients[i].Name) }); at >= 0 {
			ingredients[i].Estimate = &all[at]
		}
	}
	return nil
}
