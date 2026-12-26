package repo

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// Macros stores the food diary and the goals of each person.
type Macros struct{ db *sql.DB }

// NewMacros returns a Macros repo.
func NewMacros(db *sql.DB) *Macros { return &Macros{db: db} }

// Profiles returns the household, "me" first.
func (r *Macros) Profiles(ctx context.Context) ([]domain.Profile, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Profile, error) {
		var p domain.Profile
		return p, rows.Scan(&p.Person, &p.DisplayName, &p.Goals.Kcal, &p.Goals.Protein, &p.Goals.Fat, &p.Goals.Carbs)
	}, `SELECT person, display_name, kcal_goal, protein_goal_g, fat_goal_g, carbs_goal_g FROM household_profiles ORDER BY person`)
}

// SaveProfile changes the name and goals of a person.
func (r *Macros) SaveProfile(ctx context.Context, p domain.Profile) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE household_profiles
		SET display_name = ?, kcal_goal = ?, protein_goal_g = ?, fat_goal_g = ?, carbs_goal_g = ? WHERE person = ?`,
		p.DisplayName, int(p.Goals.Kcal), int(p.Goals.Protein), int(p.Goals.Fat), int(p.Goals.Carbs), p.Person))
}

// Day returns everything the household ate on a day, in the order it was logged.
func (r *Macros) Day(ctx context.Context, date string) ([]domain.MacroEntry, error) {
	return r.entries(ctx, "log_date = ? ORDER BY id", date)
}

// Entry returns one line of the diary.
func (r *Macros) Entry(ctx context.Context, id int64) (domain.MacroEntry, error) {
	found, err := r.entries(ctx, "id = ?", id)
	if err == nil && len(found) == 0 {
		err = domain.ErrNotFound
	}
	if err != nil {
		return domain.MacroEntry{}, err
	}
	return found[0], nil
}

func (r *Macros) entries(ctx context.Context, where string, arg any) ([]domain.MacroEntry, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.MacroEntry, error) {
		var e domain.MacroEntry
		return e, rows.Scan(&e.ID, &e.Date, &e.Person, &e.Meal, &e.Name, &e.Amount, &e.Kcal, &e.Protein, &e.Fat, &e.Carbs, &e.Source, &e.Confidence)
	}, `SELECT id, log_date, person, meal_type, entry_name, coalesce(grams_or_portion, ''), kcal, protein, fat, carbs, source, confidence
		FROM macro_logs WHERE `+where, arg)
}

// Update stores a corrected entry.
func (r *Macros) Update(ctx context.Context, e domain.MacroEntry) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE macro_logs SET log_date = ?, person = ?, meal_type = ?, entry_name = ?, grams_or_portion = ?,
		kcal = ?, protein = ?, fat = ?, carbs = ?, source = ?, confidence = ? WHERE id = ?`,
		e.Date, e.Person, e.Meal, e.Name, e.Amount, e.Kcal, e.Protein, e.Fat, e.Carbs, e.Source, e.Confidence, e.ID))
}

// Totals sums up each day from one date to another, both included. Days without entries are missing.
func (r *Macros) Totals(ctx context.Context, from, to string) ([]domain.DayTotal, error) {
	entries, err := collect(ctx, r.db, func(rows *sql.Rows) (domain.DayTotal, error) {
		var d domain.DayTotal
		return d, rows.Scan(&d.Date, &d.Person, &d.Kcal, &d.Protein, &d.Fat, &d.Carbs, &d.Source, &d.Confidence)
	}, `SELECT log_date, person, kcal, protein, fat, carbs, source, confidence FROM macro_logs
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

// Add stores diary entries, all or none.
func (r *Macros) Add(ctx context.Context, entries ...domain.MacroEntry) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertEntries(ctx, tx, entries); err != nil {
		return err
	}
	return tx.Commit()
}

func insertEntries(ctx context.Context, tx *sql.Tx, entries []domain.MacroEntry) error {
	for _, e := range entries {
		if _, err := tx.ExecContext(ctx, `INSERT INTO macro_logs
			(log_date, person, meal_type, entry_name, session_id, product_id, grams_or_portion, kcal, protein, fat, carbs, source, confidence)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.Date, e.Person, e.Meal, e.Name, e.SessionID, e.ProductID, e.Amount, e.Kcal, e.Protein, e.Fat, e.Carbs, e.Source, e.Confidence); err != nil {
			return fmt.Errorf("log food: %w", err)
		}
	}
	return nil
}

// Delete removes a diary entry.
func (r *Macros) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM macro_logs WHERE id = ?", id))
}
