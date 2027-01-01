package repo

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// Macros stores the food diary, and the names and goals of both people.
type Macros struct{ db *sql.DB }

// NewMacros returns a Macros repo.
func NewMacros(db *sql.DB) *Macros { return &Macros{db: db} }

// Profiles returns both people in the order of domain.People.
func (r *Macros) Profiles(ctx context.Context) ([]domain.Profile, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Profile, error) {
		var p domain.Profile
		var name string
		err := rows.Scan(&p.Person, &name, &p.Goals.By, &p.Goals.Kcal, &p.Goals.Protein, &p.Goals.Fat, &p.Goals.Carbs)
		return p.Named(name), err
	}, `SELECT person, display_name, goal_by, kcal_goal, protein_goal_g, fat_goal_g, carbs_goal_g FROM household_profiles ORDER BY person`)
}

// SetName changes the name of a person. An empty one forgets it.
func (r *Macros) SetName(ctx context.Context, person, name string) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE household_profiles SET display_name = ? WHERE person = ?", name, person))
}

// SetGoals changes the daily goals of a person.
func (r *Macros) SetGoals(ctx context.Context, person string, g domain.Goals) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE household_profiles
		SET goal_by = ?, kcal_goal = ?, protein_goal_g = ?, fat_goal_g = ?, carbs_goal_g = ? WHERE person = ?`,
		g.By, int(g.Kcal), int(g.Protein), int(g.Fat), int(g.Carbs), person))
}

// AskName reports whether somebody should ask a person for their name. That is true only once.
func (r *Macros) AskName(ctx context.Context, person string) (bool, error) {
	err := mustAffect(r.db.ExecContext(ctx, "UPDATE household_profiles SET name_asked = 1 WHERE person = ? AND display_name = '' AND name_asked = 0", person))
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Day returns everything the household ate on a day, in the order it was logged.
func (r *Macros) Day(ctx context.Context, date string) ([]domain.MacroEntry, error) {
	return entries(ctx, r.db, "log_date = ? ORDER BY id", date)
}

// Since returns everything that the household ate since a day.
func (r *Macros) Since(ctx context.Context, date string) ([]domain.MacroEntry, error) {
	return entries(ctx, r.db, "log_date >= ? ORDER BY log_date, id", date)
}

// Elsewhere returns what of that came neither from the fridge nor from a recipe.
func (r *Macros) Elsewhere(ctx context.Context, since string) ([]domain.MacroEntry, error) {
	return entries(ctx, r.db, "log_date >= ? AND product_id IS NULL AND dish_id IS NULL AND typed_over IS NULL ORDER BY log_date, id", since)
}

func entries(ctx context.Context, db querier, where string, arg any) ([]domain.MacroEntry, error) {
	found, err := collect(ctx, db, func(rows *sql.Rows) (domain.MacroEntry, error) {
		var e domain.MacroEntry
		return e, rows.Scan(all(&e.ID, &e.Date, &e.Person, &e.Meal, &e.Name, &e.Amount, macroFields(&e.Macros), &e.Source, &e.Confidence,
			&e.ProductID, &e.Eaten, &e.Taken, &e.DishID, &e.TypedOver, &e.Portion, &e.RecipeID)...)
	}, `SELECT id, log_date, person, meal_type, entry_name, coalesce(grams_or_portion, ''), `+macroColumns+`, source, confidence,
		product_id, eaten_grams, taken_grams, dish_id, typed_over, portion,
		(SELECT coalesce(i.written_id, d.recipe_id) FROM dishes d LEFT JOIN improvisations i ON i.recipe_id = d.recipe_id WHERE d.id = macro_logs.dish_id)
		FROM macro_logs WHERE `+where, arg)
	for i := range found {
		if e := &found[i]; err == nil && e.DishID != nil {
			var parts []domain.DishPart
			parts, err = dishParts(ctx, db, *e.DishID, e.ID)
			e.Serve(e.Portion, parts)
		}
	}
	return found, err
}

// change changes the diary in one transaction. The work returns the entries that have changed, as they are then, or the one that it has removed.
func (r *Macros) change(ctx context.Context, removed bool, work func(*sql.Tx) ([]domain.MacroEntry, error)) (domain.Receipt, []domain.MacroEntry, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Receipt{}, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	before, err := allProducts(ctx, tx)
	if err != nil {
		return domain.Receipt{}, nil, err
	}
	changed, err := work(tx)
	if err != nil {
		return domain.Receipt{}, nil, err
	}
	receipt, err := write(ctx, tx, before, changed, removed)
	if err != nil {
		return domain.Receipt{}, nil, err
	}
	return receipt, changed, tx.Commit()
}

// write writes a receipt for these entries, which are all of one dish or only one. Before is what the fridge had.
func write(ctx context.Context, q querier, before []domain.Product, changed []domain.MacroEntry, removed bool) (domain.Receipt, error) {
	var receipt domain.Receipt
	products, err := allProducts(ctx, q)
	if err != nil {
		return receipt, err
	}
	receipt.Fridge = domain.Moved(before, products)
	var day []domain.MacroEntry
	for i, e := range changed {
		if i > 0 && e.Date == changed[i-1].Date {
			continue
		}
		others, err := entries(ctx, q, "log_date = ? ORDER BY id", e.Date)
		if err != nil {
			return receipt, err
		}
		day = append(day, others...)
	}
	receipt.List(changed, removed, day)
	if len(changed) == 0 || changed[0].DishID == nil {
		return receipt, nil
	}
	e := changed[0]
	dish := domain.DishState{ID: *e.DishID, RecipeID: e.RecipeID, Parts: len(e.Parts), Differs: []domain.Difference{}}
	var eaten float64
	err = q.QueryRowContext(ctx, "SELECT NOT d.is_logged, d.cooked_on, "+eatenOf+" FROM dishes d WHERE d.id = ?", *e.DishID).Scan(&dish.Cooked, &dish.CookedOn, &eaten)
	if errors.Is(err, sql.ErrNoRows) { // it went with its last entry
		return receipt, nil
	}
	if err != nil {
		return receipt, fmt.Errorf("read dish: %w", err)
	}
	if dish.Cooked {
		left := domain.LeftOf(eaten)
		dish.Left = &left
	}
	receipt.Dish = &dish
	if e.RecipeID != nil {
		recipe, err := getRecipe(ctx, q, *e.RecipeID)
		if err != nil {
			return receipt, err
		}
		receipt.Dish.Differs = domain.Differs(e.Parts, recipe.Parts(products))
	}
	return receipt, nil
}

// Receipt writes a receipt for a dish that has changed together with its improvisation.
func (r *Macros) Receipt(ctx context.Context, dish int64, before []domain.Product) (domain.Receipt, error) {
	changed, err := entries(ctx, r.db, eatersOf, dish)
	if err != nil {
		return domain.Receipt{}, err
	}
	return write(ctx, r.db, before, changed, false)
}

// Correct changes an entry, and takes the difference out of the fridge or puts it back.
func (r *Macros) Correct(ctx context.Context, id int64, change func(*domain.MacroEntry) error) (domain.Receipt, error) {
	receipt, _, err := r.change(ctx, false, func(tx *sql.Tx) ([]domain.MacroEntry, error) {
		e, err := oneEntry(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		before := e.Eaten
		if err := change(&e); err != nil {
			return nil, err
		}
		if err := moveStock(ctx, tx, &e, before); err != nil {
			return nil, err
		}
		if err := updateEntry(ctx, tx, e); err != nil {
			return nil, err
		}
		return entries(ctx, tx, "id = ?", id)
	})
	return receipt, err
}

func updateEntry(ctx context.Context, tx *sql.Tx, e domain.MacroEntry) error {
	if err := mustAffect(tx.ExecContext(ctx, `UPDATE macro_logs SET log_date = ?, person = ?, meal_type = ?, entry_name = ?, grams_or_portion = ?,
		kcal = ?, protein = ?, fat = ?, carbs = ?, fiber = ?, fiber_estimated = ?, fiber_unknown_kcal = ?, source = ?, confidence = ?, eaten_grams = ?, taken_grams = ?, dish_id = ?, typed_over = ?, portion = ? WHERE id = ?`,
		all(e.Date, e.Person, e.Meal, e.Name, e.Amount, macroValues(e.Macros), e.Source, e.Confidence, e.Eaten, e.Taken, e.DishID, e.TypedOver, e.Portion, e.ID)...)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM eaten_parts WHERE log_id = ?", e.ID); err != nil {
		return fmt.Errorf("forget own amounts: %w", err)
	}
	for _, p := range e.Parts {
		if !p.Own {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO eaten_parts (log_id, part_id, grams) VALUES (?, ?, ?)", e.ID, p.ID, p.Grams); err != nil {
			return fmt.Errorf("store own amount: %w", err)
		}
	}
	return nil
}

// Improvised returns what is in a dish, and the improvisation that it belongs to, or 0.
func (r *Macros) Improvised(ctx context.Context, dish int64) (id int64, parts []domain.DishPart, err error) {
	if err := r.db.QueryRowContext(ctx, "SELECT coalesce(max(recipe_id), 0) FROM improvisations WHERE dish_id = ?", dish).Scan(&id); err != nil {
		return 0, nil, fmt.Errorf("find improvisation: %w", err)
	}
	parts, err = dishParts(ctx, r.db, dish, 0)
	return id, parts, err
}

func oneEntry(ctx context.Context, tx *sql.Tx, id int64) (domain.MacroEntry, error) {
	found, err := entries(ctx, tx, "id = ?", id)
	if err != nil {
		return domain.MacroEntry{}, err
	}
	if len(found) == 0 {
		return domain.MacroEntry{}, domain.ErrNotFound
	}
	return found[0], nil
}

// moveStock takes what somebody ate out of the fridge, or puts it back, when the entry was about another amount before.
func moveStock(ctx context.Context, tx *sql.Tx, e *domain.MacroEntry, before float64) error {
	if e.ProductID == nil || e.Eaten == before {
		return nil
	}
	return changeStock(ctx, tx, *e.ProductID, func(d *domain.ProductDraft) { e.MoveStock(d, before) })
}

// Habits returns what the household has eaten at least twice since a day, the most frequent first, with the last amount of it.
func (r *Macros) Habits(ctx context.Context, since string, most int) ([]domain.Habit, error) {
	// SQLite takes the amount from the row with the highest id.
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Habit, error) {
		var h domain.Habit
		var last int64
		return h, rows.Scan(&h.Name, &h.Amount, &h.Times, &last)
	}, `SELECT entry_name, coalesce(grams_or_portion, ''), count(DISTINCT log_date || meal_type) AS times, max(id) FROM macro_logs
		WHERE log_date >= ? GROUP BY entry_name HAVING times > 1 ORDER BY times DESC, entry_name LIMIT ?`, since, most)
}

// Totals sums up each day from one date to another, both included. Days without entries are missing.
func (r *Macros) Totals(ctx context.Context, from, to string) ([]domain.DayTotal, error) {
	entries, err := collect(ctx, r.db, func(rows *sql.Rows) (domain.DayTotal, error) {
		var d domain.DayTotal
		return d, rows.Scan(all(&d.Date, &d.Person, macroFields(&d.Macros), &d.Source, &d.Confidence)...)
	}, `SELECT log_date, person, `+macroColumns+`, source, confidence FROM macro_logs
		WHERE log_date BETWEEN ? AND ? ORDER BY log_date, person`, from, to)
	if err != nil {
		return nil, err
	}
	days := []domain.DayTotal{}
	var blend domain.Blend
	for _, e := range entries {
		if n := len(days); n == 0 || days[n-1].Date != e.Date || days[n-1].Person != e.Person {
			days, blend = append(days, domain.DayTotal{Date: e.Date, Person: e.Person}), domain.Blend{}
		}
		day := &days[len(days)-1]
		blend.Add(e.Kcal, e.Origin)
		day.Macros, day.Origin = day.Plus(e.Macros), blend.Origin()
	}
	return days, nil
}

// Add stores a diary entry, and takes the food out of the fridge if it comes from there.
func (r *Macros) Add(ctx context.Context, e domain.MacroEntry) (domain.LoggedEntry, error) {
	return r.add(ctx, func(tx *sql.Tx) (int64, error) {
		if err := moveStock(ctx, tx, &e, 0); err != nil {
			return 0, err
		}
		return insertEntry(ctx, tx, e)
	})
}

func (r *Macros) add(ctx context.Context, work func(*sql.Tx) (id int64, err error)) (domain.LoggedEntry, error) {
	receipt, added, err := r.change(ctx, false, func(tx *sql.Tx) ([]domain.MacroEntry, error) {
		id, err := work(tx)
		if err != nil {
			return nil, err
		}
		return entries(ctx, tx, "id = ?", id)
	})
	if err != nil {
		return domain.LoggedEntry{}, err
	}
	return domain.LoggedEntry{MacroEntry: added[0], Receipt: receipt}, nil
}

func insertEntry(ctx context.Context, tx *sql.Tx, e domain.MacroEntry) (id int64, err error) {
	if err := tx.QueryRowContext(ctx, `INSERT INTO macro_logs
		(log_date, person, meal_type, entry_name, dish_id, portion, product_id, grams_or_portion, `+macroColumns+`, source, confidence,
		eaten_grams, taken_grams)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		all(e.Date, e.Person, e.Meal, e.Name, e.DishID, e.Portion, e.ProductID, e.Amount, macroValues(e.Macros), e.Source, e.Confidence,
			e.Eaten, e.Taken)...).Scan(&id); err != nil {
		return 0, fmt.Errorf("log food: %w", err)
	}
	return id, nil
}

// Delete removes a diary entry, and puts back what it took out of the fridge. A dish that was only logged goes with its last entry.
func (r *Macros) Delete(ctx context.Context, id int64) (domain.Receipt, error) {
	receipt, _, err := r.change(ctx, true, func(tx *sql.Tx) ([]domain.MacroEntry, error) {
		gone, err := oneEntry(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		e := gone
		e.Eaten = 0
		if err := moveStock(ctx, tx, &e, gone.Eaten); err != nil {
			return nil, err
		}
		if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM macro_logs WHERE id = ?", id)); err != nil {
			return nil, err
		}
		if dish := cmp.Or(gone.DishID, gone.TypedOver); dish != nil {
			err = forgetDish(ctx, tx, *dish)
		}
		return []domain.MacroEntry{gone}, err
	})
	return receipt, err
}
