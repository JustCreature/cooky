package repo

import (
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

func entries(ctx context.Context, db querier, where string, arg any) ([]domain.MacroEntry, error) {
	found, err := collect(ctx, db, func(rows *sql.Rows) (domain.MacroEntry, error) {
		var e domain.MacroEntry
		return e, rows.Scan(all(&e.ID, &e.Date, &e.Person, &e.Meal, &e.Name, &e.Amount, macroFields(&e.Macros), &e.Source, &e.Confidence,
			&e.ProductID, &e.Eaten, &e.Taken, &e.DishID, &e.Portion, &e.RecipeID)...)
	}, `SELECT id, log_date, person, meal_type, entry_name, coalesce(grams_or_portion, ''), `+macroColumns+`, source, confidence,
		product_id, eaten_grams, taken_grams, dish_id, portion,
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

// Correct changes an entry, and takes the difference out of the fridge or puts it back.
func (r *Macros) Correct(ctx context.Context, id int64, change func(*domain.MacroEntry) error) error {
	return r.edit(ctx, id, func(tx *sql.Tx, e domain.MacroEntry) error {
		before := e.Eaten
		if err := change(&e); err != nil {
			return err
		}
		if err := moveStock(ctx, tx, &e, before); err != nil {
			return err
		}
		return updateEntry(ctx, tx, e)
	})
}

func updateEntry(ctx context.Context, tx *sql.Tx, e domain.MacroEntry) error {
	if err := mustAffect(tx.ExecContext(ctx, `UPDATE macro_logs SET log_date = ?, person = ?, meal_type = ?, entry_name = ?, grams_or_portion = ?,
		kcal = ?, protein = ?, fat = ?, carbs = ?, fiber = ?, fiber_estimated = ?, fiber_unknown_kcal = ?, source = ?, confidence = ?, eaten_grams = ?, taken_grams = ?, dish_id = ?, portion = ? WHERE id = ?`,
		all(e.Date, e.Person, e.Meal, e.Name, e.Amount, macroValues(e.Macros), e.Source, e.Confidence, e.Eaten, e.Taken, e.DishID, e.Portion, e.ID)...)); err != nil {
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

// edit reads an entry and changes it in one transaction.
func (r *Macros) edit(ctx context.Context, id int64, change func(*sql.Tx, domain.MacroEntry) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	found, err := entries(ctx, tx, "id = ?", id)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return domain.ErrNotFound
	}
	if err := change(tx, found[0]); err != nil {
		return err
	}
	return tx.Commit()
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

// Add stores a diary entry, takes the food out of the fridge if it comes from there, and returns the id.
func (r *Macros) Add(ctx context.Context, e domain.MacroEntry) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := moveStock(ctx, tx, &e, 0); err != nil {
		return 0, err
	}
	id, err := insertEntry(ctx, tx, e)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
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

// Delete removes a diary entry, and puts back what it took out of the fridge.
func (r *Macros) Delete(ctx context.Context, id int64) error {
	return r.edit(ctx, id, func(tx *sql.Tx, e domain.MacroEntry) error {
		before := e.Eaten
		e.Eaten = 0
		if err := moveStock(ctx, tx, &e, before); err != nil {
			return err
		}
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM macro_logs WHERE id = ?", id))
	})
}
