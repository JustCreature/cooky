package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// insertDish stores a dish, and takes its parts out of the fridge. A dish that was only logged gives them back when nobody eats from it any more.
func insertDish(ctx context.Context, tx *sql.Tx, recipeID int64, on string, logged bool, parts []domain.DishPart) (id int64, err error) {
	if err := tx.QueryRowContext(ctx, "INSERT INTO dishes (recipe_id, cooked_on, is_logged) VALUES (?, ?, ?) RETURNING id", recipeID, on, logged).Scan(&id); err != nil {
		return 0, fmt.Errorf("store dish: %w", err)
	}
	for _, p := range parts {
		if p.ProductID != nil { // it can have been deleted since then
			if err := changeStock(ctx, tx, *p.ProductID, func(d *domain.ProductDraft) { p.Taken = d.Use(p.InDish) }); err != nil {
				return 0, err
			}
		}
		if err := insertPart(ctx, tx, id, p); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func insertPart(ctx context.Context, tx *sql.Tx, dishID int64, p domain.DishPart) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO dish_parts (dish_id, product_id, name, amount, missing, grams, taken_grams, `+macroColumns+`, source, confidence, is_estimated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		all(dishID, p.ProductID, p.Name, p.Amount, p.Missing, p.InDish, p.Taken, macroValues(p.Whole), p.Source, p.Confidence, p.IsEstimated)...); err != nil {
		return fmt.Errorf("store part of a dish: %w", err)
	}
	return nil
}

// dishParts returns what is in a dish, with what the owner of a diary entry ate of it when that was not their portion.
func dishParts(ctx context.Context, q querier, dishID, logID int64) ([]domain.DishPart, error) {
	return collect(ctx, q, func(rows *sql.Rows) (domain.DishPart, error) {
		var p domain.DishPart
		return p, rows.Scan(all(&p.ID, &p.ProductID, &p.Name, &p.Amount, &p.Missing, &p.InDish, &p.Taken, macroFields(&p.Whole), &p.Source, &p.Confidence, &p.IsEstimated, &p.Own, &p.Grams)...)
	}, `SELECT p.id, p.product_id, p.name, p.amount, p.missing, p.grams, p.taken_grams, `+macroColumns+`, p.source, p.confidence, p.is_estimated,
		e.grams IS NOT NULL, coalesce(e.grams, 0)
		FROM dish_parts p LEFT JOIN eaten_parts e ON e.part_id = p.id AND e.log_id = ? WHERE p.dish_id = ? ORDER BY p.id`, logID, dishID)
}

// eatersOf finds the diary entries of a dish.
const eatersOf = "dish_id = ? ORDER BY id"

// eatenOf is how much of a dish d people have eaten on all days, also where they have typed other values since then: 1 is all of it.
const eatenOf = "(SELECT coalesce(sum(l.portion), 0) FROM macro_logs l WHERE d.id IN (l.dish_id, l.typed_over))"

// findDish returns the newest dish that fits, or 0.
func findDish(ctx context.Context, tx *sql.Tx, where string, args ...any) (id int64, err error) {
	err = tx.QueryRowContext(ctx, "SELECT d.id FROM dishes d WHERE "+where+" ORDER BY d.cooked_on DESC, d.id DESC LIMIT 1", args...).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("find dish: %w", err)
	}
	return id, nil
}

// ofRecipe is true for a dish d of the recipe ?1, which can have been written of a dish that somebody has improvised.
const ofRecipe = "(d.recipe_id = ?1 OR d.recipe_id IN (SELECT recipe_id FROM improvisations WHERE written_id = ?1))"

// dishOfDay returns the dish of a recipe that was cooked or logged on the day of an entry, or 0. Of leftovers, it is the one that somebody eats at the
// same meal, whatever the portions add up to: two people at one table do not eat two dishes.
func dishOfDay(ctx context.Context, tx *sql.Tx, recipeID int64, e domain.MacroEntry) (int64, error) {
	return findDish(ctx, tx, ofRecipe+` AND (NOT d.is_logged AND d.cooked_on = ?2 OR EXISTS (SELECT 1 FROM macro_logs l
		WHERE d.id IN (l.dish_id, l.typed_over) AND l.log_date = ?2 AND (d.is_logged OR l.meal_type = ?3)))`, recipeID, e.Date, e.Meal)
}

// leftovers returns the newest dish of a recipe that was cooked in the three days before and has enough left for a portion, or 0. While the recipe is
// on the stove again, people eat that.
func leftovers(ctx context.Context, tx *sql.Tx, recipeID int64, e domain.MacroEntry, portion float64) (int64, error) {
	type rest struct {
		id    int64
		eaten float64
	}
	dishes, err := collect(ctx, tx, func(rows *sql.Rows) (r rest, err error) { return r, rows.Scan(&r.id, &r.eaten) }, "SELECT d.id, "+eatenOf+" FROM dishes d WHERE "+ofRecipe+`
		AND NOT d.is_logged AND d.cooked_on BETWEEN date(?2, '-3 days') AND date(?2, '-1 day') AND EXISTS (SELECT 1 FROM dish_parts p WHERE p.dish_id = d.id)
		AND NOT EXISTS (SELECT 1 FROM cooking_sessions s WHERE s.status = 'active' AND s.recipe_id = ?1) ORDER BY d.cooked_on DESC, d.id DESC`, recipeID, e.Date)
	if err != nil {
		return 0, err
	}
	if at := slices.IndexFunc(dishes, func(r rest) bool { return domain.Serves(r.eaten, portion) }); at >= 0 {
		return dishes[at].id, nil
	}
	return 0, nil
}

// AddPortion logs a part of a recipe. When it was cooked on that day, or somebody eats from it already, everybody eats from the same dish, and otherwise
// from what is left of a dish that was cooked shortly before. Without any of these, it is a new one with these parts, and the fridge gives them once.
// A recipe that was eaten is not planned any more. The check can refuse the entry before it is stored.
func (r *Macros) AddPortion(ctx context.Context, e domain.MacroEntry, recipe domain.Recipe, portion float64, parts []domain.DishPart, check func(domain.MacroEntry) error) (domain.LoggedEntry, error) {
	unplanned := false
	logged, err := r.add(ctx, func(tx *sql.Tx) (int64, error) {
		dish, err := dishOfDay(ctx, tx, recipe.ID, e)
		if err == nil && dish == 0 {
			dish, err = leftovers(ctx, tx, recipe.ID, e, portion)
		}
		if err != nil {
			return 0, err
		}
		if dish == 0 {
			if dish, err = insertDish(ctx, tx, recipe.ID, e.Date, true, parts); err != nil {
				return 0, err
			}
			if unplanned = recipe.IsPlanned; unplanned {
				if err := unplan(ctx, tx, recipe.ID); err != nil {
					return 0, err
				}
			}
		}
		if parts, err = dishParts(ctx, tx, dish, 0); err != nil {
			return 0, err
		}
		e.DishID = &dish
		e.Serve(portion, parts)
		if err := check(e); err != nil {
			return 0, err
		}
		return insertEntry(ctx, tx, e)
	})
	if logged.Dish != nil {
		logged.Dish.Unplanned = unplanned
	}
	return logged, err
}

// serveDish makes a dish of the diary of what was cooked, and takes it out of the fridge. When somebody has logged this recipe since they began to cook,
// that was the same food: their dish becomes this one, so that the fridge gives nothing twice.
func serveDish(ctx context.Context, tx *sql.Tx, recipeID int64, s Served, parts []domain.DishPart) (int64, error) {
	dish, err := findDish(ctx, tx, `d.is_logged AND d.recipe_id = ?
		AND EXISTS (SELECT 1 FROM macro_logs l WHERE d.id IN (l.dish_id, l.typed_over) AND l.log_date BETWEEN ? AND ?)`, recipeID, s.Since, s.On)
	if err != nil {
		return 0, err
	}
	if dish == 0 {
		return insertDish(ctx, tx, recipeID, s.On, false, append(parts, s.Unknown...))
	}
	logged, err := dishParts(ctx, tx, dish, 0)
	if err != nil {
		return 0, err
	}
	var contents []domain.PartAmount
	for _, p := range parts {
		switch {
		case p.ProductID != nil:
			contents = append(contents, domain.PartAmount{ProductID: *p.ProductID, Grams: p.InDish})
		case p.IsEstimated:
			s.Unknown = append(s.Unknown, p)
		}
	}
	for _, p := range logged { // somebody can have said by now what the bun weighs
		if p.Missing == "" && p.ProductID != nil && slices.ContainsFunc(s.Unknown, p.AsWritten) {
			contents = append(contents, domain.PartAmount{ID: p.ID, ProductID: *p.ProductID, Grams: p.InDish})
			s.Unknown = slices.DeleteFunc(s.Unknown, p.Same)
		}
	}
	if err := correctDish(ctx, tx, dish, domain.Differences(logged, contents)); err != nil {
		return 0, err
	}
	if err := setApart(ctx, tx, dish, s.Unknown); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE dishes SET is_logged = 0, cooked_on = min(cooked_on, ?) WHERE id = ?", s.On, dish); err != nil {
		return 0, fmt.Errorf("cook a logged dish: %w", err)
	}
	if len(s.Eaten) > 0 { // now they say who has eaten how much of it at this meal
		if _, err := tx.ExecContext(ctx, "DELETE FROM macro_logs WHERE ? IN (dish_id, typed_over) AND log_date = ? AND meal_type = ?", dish, s.On, s.Eaten[0].Meal); err != nil {
			return 0, fmt.Errorf("replace what was logged: %w", err)
		}
	}
	return dish, nil
}

// setApart makes these the only parts of a dish that the fridge does not give.
func setApart(ctx context.Context, tx *sql.Tx, dish int64, apart []domain.DishPart) error {
	parts, err := dishParts(ctx, tx, dish, 0)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if p.IsApart() && !slices.ContainsFunc(apart, p.AsWritten) {
			if _, err := tx.ExecContext(ctx, "DELETE FROM dish_parts WHERE id = ?", p.ID); err != nil {
				return fmt.Errorf("remove part of a dish: %w", err)
			}
		}
	}
	for _, p := range apart {
		if slices.ContainsFunc(parts, func(q domain.DishPart) bool {
			gone := q.ProductID == nil && q.Missing == "" && !q.IsEstimated // the dish still knows its calories, only the fridge does not
			return (q.Missing != "" || q.IsEstimated) && p.AsWritten(q) || gone && p.Same(q)
		}) {
			continue
		}
		if err := insertPart(ctx, tx, dish, p); err != nil {
			return err
		}
	}
	return nil
}

// forgetDish removes a dish that was only logged when nobody eats from it any more, and gives the fridge back what it took. What was cooked is gone.
func forgetDish(ctx context.Context, tx *sql.Tx, id int64) error {
	over, err := findDish(ctx, tx, "d.id = ? AND d.is_logged AND NOT EXISTS (SELECT 1 FROM macro_logs l WHERE d.id IN (l.dish_id, l.typed_over))", id)
	if err != nil || over == 0 {
		return err
	}
	parts, err := dishParts(ctx, tx, id, 0)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if p.ProductID == nil {
			continue
		}
		if err := changeStock(ctx, tx, *p.ProductID, func(d *domain.ProductDraft) { d.GiveBack(p.Taken) }); err != nil {
			return err
		}
	}
	return mustAffect(tx.ExecContext(ctx, "DELETE FROM dishes WHERE id = ?", id))
}

// CorrectDish changes what went into a dish. The fridge and the diary of everybody who ate from it follow.
func (r *Macros) CorrectDish(ctx context.Context, id int64, c domain.DishChange) (domain.Receipt, error) {
	receipt, _, err := r.change(ctx, false, func(tx *sql.Tx) ([]domain.MacroEntry, error) {
		if err := correctDish(ctx, tx, id, c.Parts); err != nil {
			return nil, err
		}
		return entries(ctx, tx, eatersOf, id)
	})
	return receipt, err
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
		at, err := change.In(parts)
		switch {
		case err != nil:
		case at >= 0:
			if change.ProductID != 0 {
				parts[at].ProductID = &change.ProductID
			}
			err = correctPart(ctx, tx, parts[at], change.Grams, true)
		case change.Grams > 0:
			err = addPart(ctx, tx, id, change.ProductID, change.Grams)
		}
		if err != nil {
			return err
		}
	}
	return serveAgain(ctx, tx, id)
}

// serveAgain calculates what everybody ate from the new parts of a dish.
func serveAgain(ctx context.Context, tx *sql.Tx, dish int64) error {
	eaten, err := entries(ctx, tx, eatersOf, dish)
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

// correctPart changes how much of something is in a dish. When something was missing about it, that may be known by now. The fridge follows, unless
// somebody has counted since then what it has.
func correctPart(ctx context.Context, tx *sql.Tx, p domain.DishPart, grams float64, fridge bool) error {
	before := p.InDish
	if p.Missing == domain.MissingProduct || p.IsEstimated && p.ProductID != nil {
		p.InDish = 0 // the fridge did not know what to give
	}
	switch {
	case p.ProductID == nil || !fridge:
		p.Correct(grams, nil)
	default:
		if err := changeStock(ctx, tx, *p.ProductID, func(d *domain.ProductDraft) { p.Correct(grams, d) }); err != nil {
			return err
		}
	}
	if grams == 0 {
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM dish_parts WHERE id = ?", p.ID))
	}
	if before > 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE eaten_parts SET grams = grams * ? WHERE part_id = ?", grams/before, p.ID); err != nil {
			return fmt.Errorf("correct own amounts: %w", err)
		}
	}
	if (p.Missing != "" || p.IsEstimated) && p.ProductID != nil {
		product, err := oneProduct(ctx, tx, "id = ?", *p.ProductID)
		if err != nil {
			return err
		}
		p.Learn(product)
	}
	return savePart(ctx, tx, p)
}

func savePart(ctx context.Context, tx *sql.Tx, p domain.DishPart) error {
	return mustAffect(tx.ExecContext(ctx, `UPDATE dish_parts SET product_id = ?, name = ?, amount = ?, missing = ?, is_estimated = ?, grams = ?, taken_grams = ?,
		kcal = ?, protein = ?, fat = ?, carbs = ?, fiber = ?, fiber_estimated = ?, fiber_unknown_kcal = ?, source = ?, confidence = ? WHERE id = ?`,
		all(p.ProductID, p.Name, p.Amount, p.Missing, p.IsEstimated, p.InDish, p.Taken, macroValues(p.Whole), p.Source, p.Confidence, p.ID)...))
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

// CompleteDishes tells the dishes since a day what was missing about a product, when that is known now, and reports whether there were any. Without
// counted, the fridge gives what it could not give before.
func (r *Products) CompleteDishes(ctx context.Context, id int64, since time.Time, counted bool) (some bool, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	product, err := oneProduct(ctx, tx, "id = ?", id)
	if err != nil {
		return false, err
	}
	dishes, err := collect(ctx, tx, func(rows *sql.Rows) (dish int64, err error) { return dish, rows.Scan(&dish) },
		"SELECT DISTINCT d.id FROM dishes d JOIN dish_parts p ON p.dish_id = d.id WHERE d.cooked_on >= ? AND (p.missing <> '' OR p.is_estimated) AND coalesce(p.product_id, ?) = ?",
		since.Format(time.DateOnly), id, id)
	if err != nil {
		return false, err
	}
	for _, dish := range dishes {
		parts, err := dishParts(ctx, tx, dish, 0)
		if err != nil {
			return false, err
		}
		for _, p := range parts {
			if !p.About(product) {
				continue
			}
			p.ProductID, some = &product.ID, true
			if grams, ok := p.Weight(product); ok {
				err = correctPart(ctx, tx, p, grams, !counted)
			} else {
				p.Learn(product)
				err = savePart(ctx, tx, p)
			}
			if err != nil {
				return false, err
			}
		}
		if err := serveAgain(ctx, tx, dish); err != nil {
			return false, err
		}
	}
	return some, tx.Commit()
}
