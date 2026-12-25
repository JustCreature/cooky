package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const homeColumns = "id, type, title, due_at, is_completed"

// Home stores tasks and calendar events.
type Home struct{ db *sql.DB }

// NewHome returns a Home repo.
func NewHome(db *sql.DB) *Home { return &Home{db: db} }

// Tasks returns all tasks, open ones first, newest first.
func (r *Home) Tasks(ctx context.Context) ([]domain.HomeItem, error) {
	return r.list(ctx, "SELECT "+homeColumns+" FROM home_items WHERE type = 'task' ORDER BY is_completed, id DESC")
}

// Events returns calendar events that start in [from, to).
func (r *Home) Events(ctx context.Context, from, to time.Time) ([]domain.HomeItem, error) {
	return r.list(ctx, "SELECT "+homeColumns+` FROM home_items
		WHERE type = 'calendar' AND due_at >= ? AND due_at < ? ORDER BY due_at, id`, from.UTC(), to.UTC())
}

// Create stores a new item and returns it with its id.
func (r *Home) Create(ctx context.Context, item domain.HomeItem) (domain.HomeItem, error) {
	var due any
	if item.DueAt != nil {
		due = item.DueAt.UTC()
	}
	err := r.db.QueryRowContext(ctx, "INSERT INTO home_items (type, title, due_at) VALUES (?, ?, ?) RETURNING id",
		item.Type, item.Title, due).Scan(&item.ID)
	if err != nil {
		return item, fmt.Errorf("create home item: %w", err)
	}
	return item, nil
}

// SetCompleted checks or unchecks an item.
func (r *Home) SetCompleted(ctx context.Context, id int64, completed bool) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE home_items SET is_completed = ? WHERE id = ?", completed, id))
}

// Delete removes an item.
func (r *Home) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM home_items WHERE id = ?", id))
}

func (r *Home) list(ctx context.Context, query string, args ...any) ([]domain.HomeItem, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.HomeItem, error) {
		var item domain.HomeItem
		err := rows.Scan(&item.ID, &item.Type, &item.Title, &item.DueAt, &item.IsCompleted)
		return item, err
	}, query, args...)
}
