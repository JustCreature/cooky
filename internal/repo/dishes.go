package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

func insertDish(ctx context.Context, tx *sql.Tx, recipeID int64, on string, parts []domain.DishPart) (id int64, err error) {
	if err := tx.QueryRowContext(ctx, "INSERT INTO dishes (recipe_id, cooked_on) VALUES (?, ?) RETURNING id", recipeID, on).Scan(&id); err != nil {
		return 0, fmt.Errorf("store dish: %w", err)
	}
	for _, p := range parts {
		if err := insertPart(ctx, tx, id, p); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func insertPart(ctx context.Context, tx *sql.Tx, dishID int64, p domain.DishPart) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO dish_parts (dish_id, product_id, name, grams, taken_grams, kcal, protein, fat, carbs, source, confidence)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dishID, p.ProductID, p.Name, p.InDish, p.Taken, p.Whole.Kcal, p.Whole.Protein, p.Whole.Fat, p.Whole.Carbs, p.Source, p.Confidence); err != nil {
		return fmt.Errorf("store part of a dish: %w", err)
	}
	return nil
}

// dishParts returns what is in a dish, with what the owner of a diary entry ate of it when that was not their portion.
func dishParts(ctx context.Context, q querier, dishID, logID int64) ([]domain.DishPart, error) {
	return collect(ctx, q, func(rows *sql.Rows) (domain.DishPart, error) {
		var p domain.DishPart
		return p, rows.Scan(&p.ID, &p.ProductID, &p.Name, &p.InDish, &p.Taken, &p.Whole.Kcal, &p.Whole.Protein, &p.Whole.Fat, &p.Whole.Carbs,
			&p.Source, &p.Confidence, &p.Own, &p.Grams)
	}, `SELECT p.id, p.product_id, p.name, p.grams, p.taken_grams, p.kcal, p.protein, p.fat, p.carbs, p.source, p.confidence,
		e.grams IS NOT NULL, coalesce(e.grams, 0)
		FROM dish_parts p LEFT JOIN eaten_parts e ON e.part_id = p.id AND e.log_id = ? WHERE p.dish_id = ? ORDER BY p.id`, logID, dishID)
}

// AddPortion logs a part of a recipe. When it was cooked or logged on that day already, everybody eats from the same dish. Otherwise its
// parts are the ones of the recipe. The check can refuse the entry before it is stored.
func (r *Macros) AddPortion(ctx context.Context, e domain.MacroEntry, recipeID int64, portion float64, parts []domain.DishPart, check func(domain.MacroEntry) error) (domain.MacroEntry, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return e, err
	}
	defer func() { _ = tx.Rollback() }()
	var dish int64
	// The recipe can have been written of a dish that somebody has improvised on that day.
	err = tx.QueryRowContext(ctx, `SELECT id FROM dishes WHERE cooked_on = ?2
		AND (recipe_id = ?1 OR recipe_id IN (SELECT recipe_id FROM improvisations WHERE written_id = ?1)) ORDER BY id DESC LIMIT 1`, recipeID, e.Date).Scan(&dish)
	if errors.Is(err, sql.ErrNoRows) {
		dish, err = insertDish(ctx, tx, recipeID, e.Date, parts)
	}
	if err != nil {
		return e, fmt.Errorf("find dish: %w", err)
	}
	if parts, err = dishParts(ctx, tx, dish, 0); err != nil {
		return e, err
	}
	e.DishID, e.RecipeID = &dish, &recipeID
	e.Serve(portion, parts)
	if err := check(e); err != nil {
		return e, err
	}
	if e.ID, err = insertEntry(ctx, tx, e); err != nil {
		return e, err
	}
	return e, tx.Commit()
}

// CorrectDish changes what went into a dish. The fridge and the diary of everybody who ate from it follow.
func (r *Macros) CorrectDish(ctx context.Context, id int64, c domain.DishChange) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := correctDish(ctx, tx, id, c.Parts); err != nil {
		return err
	}
	return tx.Commit()
}

func correctDish(ctx context.Context, tx *sql.Tx, id int64, changes []domain.PartAmount) error {
	var known bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM dishes WHERE id = ?)", id).Scan(&known); err != nil {
		return fmt.Errorf("find dish: %w", err)
	}
	if !known {
		return domain.ErrNotFound
	}
	for _, change := range changes {
		parts, err := dishParts(ctx, tx, id, 0) // again, because the change before this one can be about the same part
		if err != nil {
			return err
		}
		at := -1
		for i, p := range parts {
			if change.ID != 0 && p.ID == change.ID || change.ProductID != 0 && p.ProductID != nil && *p.ProductID == change.ProductID {
				at = i
			}
		}
		switch {
		case at >= 0:
			err = correctPart(ctx, tx, parts[at], change.Grams)
		case change.ID != 0:
			err = fmt.Errorf("%w: this dish has no part with the id %d", domain.ErrNotFound, change.ID)
		case change.ProductID == 0:
			err = fmt.Errorf("%w: say which part was different", domain.ErrInvalid)
		case change.Grams > 0:
			err = addPart(ctx, tx, id, change.ProductID, change.Grams)
		}
		if err != nil {
			return err
		}
	}
	eaten, err := entries(ctx, tx, "dish_id = ? ORDER BY id", id) // calculated from the new parts
	if err != nil {
		return err
	}
	for _, e := range eaten {
		if err := updateEntry(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}

func correctPart(ctx context.Context, tx *sql.Tx, p domain.DishPart, grams float64) error {
	before := p.InDish
	if p.ProductID == nil {
		p.Correct(grams, nil)
	} else if err := changeStock(ctx, tx, *p.ProductID, func(d *domain.ProductDraft) { p.Correct(grams, d) }); err != nil {
		return err
	}
	if grams == 0 {
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM dish_parts WHERE id = ?", p.ID))
	}
	if _, err := tx.ExecContext(ctx, "UPDATE eaten_parts SET grams = grams * ? WHERE part_id = ?", grams/before, p.ID); err != nil {
		return fmt.Errorf("correct own amounts: %w", err)
	}
	return savePart(ctx, tx, p)
}

func savePart(ctx context.Context, tx *sql.Tx, p domain.DishPart) error {
	return mustAffect(tx.ExecContext(ctx, "UPDATE dish_parts SET grams = ?, taken_grams = ?, kcal = ?, protein = ?, fat = ?, carbs = ? WHERE id = ?",
		p.InDish, p.Taken, p.Whole.Kcal, p.Whole.Protein, p.Whole.Fat, p.Whole.Carbs, p.ID))
}

// addPart puts something into a dish that was forgotten, and takes it out of the fridge.
func addPart(ctx context.Context, tx *sql.Tx, dishID, productID int64, grams float64) error {
	product, err := oneProduct(ctx, tx, "id = ?", productID)
	if err != nil {
		return err
	}
	part := domain.PartOf(product.Used(grams))
	if err := changeStock(ctx, tx, productID, func(d *domain.ProductDraft) { part.Taken = d.Use(grams) }); err != nil {
		return err
	}
	return insertPart(ctx, tx, dishID, part)
}
