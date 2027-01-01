package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const timerColumns = `t.id, t.step_id, t.step_num, t.label, t.est_sec, t.adjust_sec, t.ends_at, t.paused_remaining_sec, t.actual_sec, t.status, t.warn_sec`

// Served is what becomes of a finished dish.
type Served struct {
	Since   string // the day on which they began to cook
	On      string // the day in the diary
	Eaten   []domain.MacroEntry
	Unknown []domain.DishPart   // what the recipe has in it, too, but nobody knows or can weigh
	Keep    *domain.RecipeDraft // when it becomes a new recipe
}

// Cooking stores cooking sessions and their timers.
type Cooking struct{ db *sql.DB }

// NewCooking returns a Cooking repo.
func NewCooking(db *sql.DB) *Cooking { return &Cooking{db: db} }

func timerFields(t *domain.Timer) []any {
	return []any{
		&t.ID, &t.StepID, &t.StepNum, &t.Label, &t.EstSec, &t.AdjustSec, &t.EndsAt, &t.PausedRemainingSec, &t.ActualSec, &t.Status, &t.WarnSec,
	}
}

// Active returns the session in progress, or nil.
func (r *Cooking) Active(ctx context.Context) (*domain.Session, error) {
	return activeSession(ctx, r.db)
}

// activeSession is Active for use inside a transaction, where the answer stays true until the commit.
func activeSession(ctx context.Context, q querier) (*domain.Session, error) {
	var s domain.Session
	err := q.QueryRowContext(ctx, `SELECT s.id, s.recipe_id, r.title, s.status, s.started_at
		FROM cooking_sessions s JOIN recipes r ON r.id = s.recipe_id WHERE s.status = 'active'`).
		Scan(&s.ID, &s.RecipeID, &s.RecipeTitle, &s.Status, &s.StartedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read active session: %w", err)
	}
	s.Timers, err = collect(ctx, q, func(rows *sql.Rows) (domain.Timer, error) {
		var t domain.Timer
		return t, rows.Scan(timerFields(&t)...)
	}, "SELECT "+timerColumns+" FROM session_timers t WHERE t.session_id = ? ORDER BY t.step_num", s.ID)
	if err != nil {
		return nil, err
	}
	s.Used, err = collect(ctx, q, func(rows *sql.Rows) (domain.Used, error) {
		var u domain.Used
		return u, rows.Scan(all(&u.ID, &u.ProductID, &u.Name, &u.Grams, macroFields(&u.Macros), &u.Source, &u.Confidence, &u.IsEstimated)...)
	}, `SELECT id, product_id, name, grams_used, `+macroColumns+`, source, confidence, is_estimated FROM session_ingredients WHERE session_id = ? ORDER BY id`, s.ID)
	return &s, err
}

// Start creates an active session with one idle timer per step and the products that are probably used.
// It changes nothing when this recipe is already active, and fails when another one is. An improvisation is paused.
func (r *Cooking) Start(ctx context.Context, recipe domain.Recipe, used []domain.Used, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	active, err := activeSession(ctx, tx)
	if err != nil {
		return err
	}
	if active != nil {
		if active.RecipeID == recipe.ID {
			return nil
		}
		return fmt.Errorf("%w: finish cooking %s first", domain.ErrConflict, active.RecipeTitle)
	}
	if err := pauseImprovisation(ctx, tx, now); err != nil {
		return err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO cooking_sessions (recipe_id, started_at)
		SELECT id, ? FROM recipes WHERE id = ? RETURNING id`, now.UTC(), recipe.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) { // deleted since the caller read it
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	for _, step := range recipe.Steps {
		if err := insertTimer(ctx, tx, id, domain.Timer{StepID: step.ID, StepNum: step.StepNum, Label: step.Title, EstSec: step.EstTimerSec}); err != nil {
			return err
		}
	}
	for _, u := range used {
		if err := insertUsed(ctx, tx, id, u); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertTimer(ctx context.Context, tx *sql.Tx, sessionID int64, t domain.Timer) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO session_timers (session_id, step_id, step_num, label, est_sec) VALUES (?, ?, ?, ?, ?)",
		sessionID, t.StepID, t.StepNum, t.Label, t.EstSec); err != nil {
		return fmt.Errorf("create timer: %w", err)
	}
	return nil
}

func insertUsed(ctx context.Context, tx execer, sessionID int64, u domain.Used) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO session_ingredients (session_id, product_id, name, grams_used, `+macroColumns+`, source, confidence, is_estimated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		all(sessionID, u.ProductID, u.Name, u.Grams, macroValues(u.Macros), u.Source, u.Confidence, u.IsEstimated)...); err != nil {
		return fmt.Errorf("create used product: %w", err)
	}
	return nil
}

// AddUsed records a product that went into the dish.
func (r *Cooking) AddUsed(ctx context.Context, sessionID int64, u domain.Used) error {
	return insertUsed(ctx, r.db, sessionID, u)
}

// UpdateUsed corrects an amount in the active session.
func (r *Cooking) UpdateUsed(ctx context.Context, u domain.Used) error {
	return updateUsed(ctx, r.db, u)
}

func updateUsed(ctx context.Context, tx execer, u domain.Used) error {
	return mustAffect(tx.ExecContext(ctx, `UPDATE session_ingredients SET grams_used = ?, kcal = ?, protein = ?, fat = ?, carbs = ?, fiber = ?, fiber_estimated = ?, fiber_unknown_kcal = ?,
		source = ?, confidence = ?
		WHERE id = ? AND session_id IN (SELECT id FROM cooking_sessions WHERE status = 'active')`,
		all(u.Grams, macroValues(u.Macros), u.Source, u.Confidence, u.ID)...))
}

// RemoveUsed deletes a product from the active session.
func (r *Cooking) RemoveUsed(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, `DELETE FROM session_ingredients
		WHERE id = ? AND session_id IN (SELECT id FROM cooking_sessions WHERE status = 'active')`, id))
}

// UpdateTimer changes a timer of the active session. Reading and writing happen in one
// transaction, so taps on two screens cannot overwrite each other.
func (r *Cooking) UpdateTimer(ctx context.Context, id int64, now time.Time, change func(domain.Timer) (domain.Timer, error)) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var t domain.Timer
	err = tx.QueryRowContext(ctx, "SELECT "+timerColumns+` FROM session_timers t
		JOIN cooking_sessions s ON s.id = t.session_id WHERE t.id = ? AND s.status = 'active'`, id).Scan(timerFields(&t)...)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read timer: %w", err)
	}
	if t, err = change(t); err != nil {
		return err
	}
	if err := saveTimer(ctx, tx, t, now); err != nil {
		return err
	}
	return tx.Commit()
}

func saveTimer(ctx context.Context, tx *sql.Tx, t domain.Timer, now time.Time) error {
	var ends any
	if t.EndsAt != nil {
		ends = t.EndsAt.UTC()
	}
	// A timer that runs again deserves a new alert. One that stays in overtime does not.
	again := t.EndsAt != nil && t.EndsAt.After(now)
	_, err := tx.ExecContext(ctx, `UPDATE session_timers SET
		notified_telegram = CASE WHEN ? THEN 0 ELSE notified_telegram END,
		adjust_sec = ?, ends_at = ?, paused_remaining_sec = ?, actual_sec = ?, status = ?, warn_sec = ?, warn_at = ? WHERE id = ?`,
		again, t.AdjustSec, ends, t.PausedRemainingSec, t.ActualSec, t.Status, t.WarnSec, domain.WarnAt(t.EndsAt, t.WarnSec, now), t.ID)
	if err != nil {
		return fmt.Errorf("save timer: %w", err)
	}
	return nil
}

// follow stores the steps and the products of a dish whose recipe has changed.
func follow(ctx context.Context, tx *sql.Tx, s *domain.Session) error {
	steps, products := []int64{}, []int64{}
	for _, t := range s.Timers {
		steps = append(steps, t.ID)
	}
	for _, u := range s.Used {
		products = append(products, u.ID)
	}
	if err := deleteOthers(ctx, tx, "DELETE FROM session_timers WHERE session_id = ? AND id NOT IN (SELECT value FROM json_each(?))", s.ID, steps); err != nil {
		return err
	}
	if err := deleteOthers(ctx, tx, "DELETE FROM session_ingredients WHERE session_id = ? AND id NOT IN (SELECT value FROM json_each(?))", s.ID, products); err != nil {
		return err
	}
	for _, t := range s.Timers {
		if t.ID == 0 {
			if err := insertTimer(ctx, tx, s.ID, t); err != nil {
				return err
			}
			continue
		}
		if err := mustAffect(tx.ExecContext(ctx, "UPDATE session_timers SET step_num = ?, label = ?, est_sec = ?, adjust_sec = ? WHERE id = ?",
			t.StepNum, t.Label, t.EstSec, t.AdjustSec, t.ID)); err != nil {
			return err
		}
	}
	for _, u := range s.Used {
		save := func() error { return updateUsed(ctx, tx, u) }
		if u.ID == 0 {
			save = func() error { return insertUsed(ctx, tx, s.ID, u) }
		}
		if err := save(); err != nil {
			return err
		}
	}
	return nil
}

// Finish closes the active session. The callback sets its final status and timers and returns who ate what.
// Reading and writing happen in one transaction, so a timer or product changed on another screen is not lost.
// A completed session also marks its recipe as cooked, and takes what was used out of the fridge. The diary keeps the dish as it was.
func (r *Cooking) Finish(ctx context.Context, now time.Time, closeSession func(*domain.Session) (Served, error)) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	s, err := activeSession(ctx, tx)
	if err != nil {
		return err
	}
	if s == nil {
		return fmt.Errorf("%w: no recipe is being cooked. An improvisation has its own way to finish it: POST /api/improvisations/{id}/finish", domain.ErrNotFound)
	}
	served, err := closeSession(s)
	if err != nil {
		return err
	}
	if served.Keep != nil {
		if _, err := insertRecipe(ctx, tx, *served.Keep); err != nil {
			return err
		}
	}
	total := int(now.Sub(s.StartedAt) / time.Second)
	if err := mustAffect(tx.ExecContext(ctx, "UPDATE cooking_sessions SET status = ?, finished_at = ?, actual_total_sec = ? WHERE id = ?",
		s.Status, now.UTC(), total, s.ID)); err != nil {
		return err
	}
	for _, t := range s.Timers {
		if err := saveTimer(ctx, tx, t, now); err != nil {
			return err
		}
	}
	if s.Status == domain.SessionCompleted {
		if _, err := tx.ExecContext(ctx, "UPDATE recipes SET is_cooked = 1, last_actual_sec = ? WHERE id = ?",
			total, s.RecipeID); err != nil {
			return fmt.Errorf("mark recipe as cooked: %w", err)
		}
		if err := unplan(ctx, tx, s.RecipeID); err != nil {
			return err
		}
		dish, err := serveDish(ctx, tx, s.RecipeID, served, s.Parts())
		if err != nil {
			return err
		}
		for _, e := range served.Eaten {
			e.DishID = &dish
			if _, err := insertEntry(ctx, tx, e); err != nil {
				return err
			}
		}
		if err := serveAgain(ctx, tx, dish); err != nil { // the dish can have more in it than this session knew
			return err
		}
	}
	return tx.Commit()
}

// DueTimers returns running timers of the active session that ended without an alert, and those that are almost over when somebody wants to
// hear about it.
func (r *Cooking) DueTimers(ctx context.Context, now time.Time) ([]domain.DueTimer, error) {
	due := func(rows *sql.Rows) (domain.DueTimer, error) {
		var d domain.DueTimer
		return d, rows.Scan(&d.ID, &d.Label, &d.RecipeTitle, &d.At, &d.Left)
	}
	over, err := collect(ctx, r.db, due, `SELECT t.id, t.label, r.title, t.ends_at, 0 FROM session_timers t
		JOIN cooking_sessions s ON s.id = t.session_id JOIN recipes r ON r.id = s.recipe_id
		WHERE s.status = 'active' AND t.status = 'running' AND t.notified_telegram = 0 AND t.ends_at <= ?
		ORDER BY t.ends_at`, now.UTC())
	if err != nil {
		return nil, err
	}
	soon, err := collect(ctx, r.db, due, `SELECT t.id, t.label, r.title, t.warn_at, t.warn_sec FROM session_timers t
		JOIN cooking_sessions s ON s.id = t.session_id JOIN recipes r ON r.id = s.recipe_id
		WHERE s.status = 'active' AND t.status = 'running' AND t.warn_at <= ? AND t.ends_at > ?
		ORDER BY t.ends_at`, now.UTC(), now.UTC())
	return append(over, soon...), err
}

// MarkNotified records that an alert was sent, unless the timer was extended in the meantime.
func (r *Cooking) MarkNotified(ctx context.Context, d domain.DueTimer) error {
	query := "UPDATE session_timers SET notified_telegram = 1 WHERE id = ? AND ends_at = ?"
	if d.Left > 0 {
		query = "UPDATE session_timers SET warn_at = NULL WHERE id = ? AND warn_at = ?"
	}
	_, err := r.db.ExecContext(ctx, query, d.ID, d.At.UTC())
	if err != nil {
		return fmt.Errorf("mark timer as notified: %w", err)
	}
	return nil
}
