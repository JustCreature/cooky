package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const kitchenTimerColumns = "id, name, started_at, ends_at, stopped_at, left_seconds, warn_seconds, improvisation_id"

// Timers stores the timers that do not belong to a recipe.
type Timers struct{ db *sql.DB }

// NewTimers returns a Timers repo.
func NewTimers(db *sql.DB) *Timers { return &Timers{db: db} }

func kitchenTimerFields(t *domain.KitchenTimer) []any {
	return []any{&t.ID, &t.Name, &t.StartedAt, &t.EndsAt, &t.StoppedAt, &t.Left, &t.Warn, &t.ImprovisationID}
}

// List returns all timers, the oldest one first.
func (r *Timers) List(ctx context.Context) ([]domain.KitchenTimer, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.KitchenTimer, error) {
		var t domain.KitchenTimer
		return t, rows.Scan(kitchenTimerFields(&t)...)
	}, "SELECT "+kitchenTimerColumns+" FROM timers ORDER BY id")
}

// Create stores a timer and returns it with its id. It belongs to the improvisation on the stove.
func (r *Timers) Create(ctx context.Context, t domain.KitchenTimer, now time.Time) (domain.KitchenTimer, error) {
	err := r.db.QueryRowContext(ctx, `INSERT INTO timers (name, started_at, ends_at, stopped_at, left_seconds, warn_seconds, warn_at, improvisation_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, (SELECT recipe_id FROM improvisations WHERE cooking_since IS NOT NULL)) RETURNING id, improvisation_id`,
		t.Name, t.StartedAt, t.EndsAt, t.StoppedAt, t.Left, t.Warn, t.WarnAt(now)).Scan(&t.ID, &t.ImprovisationID)
	if err != nil {
		return t, fmt.Errorf("create timer: %w", err)
	}
	return t, nil
}

// Update changes a timer. Reading and writing happen in one transaction, so taps on two screens cannot overwrite each other.
func (r *Timers) Update(ctx context.Context, id int64, now time.Time, change func(domain.KitchenTimer) (domain.KitchenTimer, error)) (domain.KitchenTimer, error) {
	var t domain.KitchenTimer
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return t, err
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, "SELECT "+kitchenTimerColumns+" FROM timers WHERE id = ?", id).Scan(kitchenTimerFields(&t)...)
	if errors.Is(err, sql.ErrNoRows) {
		return t, domain.ErrNotFound
	}
	if err != nil {
		return t, fmt.Errorf("read timer: %w", err)
	}
	if t, err = change(t); err != nil {
		return t, err
	}
	// A timer that runs again deserves a new alert.
	again := t.EndsAt != nil && t.EndsAt.After(now)
	if err := mustAffect(tx.ExecContext(ctx, `UPDATE timers SET name = ?, started_at = ?, ends_at = ?, stopped_at = ?, left_seconds = ?, warn_seconds = ?, warn_at = ?,
		notified = CASE WHEN ? THEN 0 ELSE notified END WHERE id = ?`,
		t.Name, t.StartedAt, t.EndsAt, t.StoppedAt, t.Left, t.Warn, t.WarnAt(now), again, id)); err != nil {
		return t, err
	}
	return t, tx.Commit()
}

// Delete removes a timer.
func (r *Timers) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM timers WHERE id = ?", id))
}

// DueTimers returns countdowns that ended without an alert, and all timers that somebody wants to hear about before that.
func (r *Timers) DueTimers(ctx context.Context, now time.Time) ([]domain.DueTimer, error) {
	due := func(rows *sql.Rows) (domain.DueTimer, error) {
		var d domain.DueTimer
		return d, rows.Scan(&d.ID, &d.Label, &d.At, &d.Left, &d.Counted)
	}
	over, err := collect(ctx, r.db, due, "SELECT id, name, ends_at, 0, 0 FROM timers WHERE notified = 0 AND ends_at <= ? ORDER BY ends_at", now.UTC())
	if err != nil {
		return nil, err
	}
	soon, err := collect(ctx, r.db, due, `SELECT id, name, warn_at, iif(ends_at IS NULL, 0, warn_seconds), iif(ends_at IS NULL, warn_seconds, 0) FROM timers
		WHERE warn_at <= ? AND (ends_at IS NULL OR ends_at > ?) ORDER BY warn_at`, now.UTC(), now.UTC())
	return append(over, soon...), err
}

// MarkNotified records that an alert was sent, unless the timer was extended in the meantime.
func (r *Timers) MarkNotified(ctx context.Context, d domain.DueTimer) error {
	query := "UPDATE timers SET notified = 1 WHERE id = ? AND ends_at = ?"
	if d.Left+d.Counted > 0 {
		query = "UPDATE timers SET warn_at = NULL WHERE id = ? AND warn_at = ?"
	}
	if _, err := r.db.ExecContext(ctx, query, d.ID, d.At.UTC()); err != nil {
		return fmt.Errorf("mark timer as notified: %w", err)
	}
	return nil
}
