package repo

import (
	"context"
	"database/sql"
	"fmt"
)

// System runs whole-database operations.
type System struct{ db *sql.DB }

// NewSystem returns a System repo.
func NewSystem(db *sql.DB) *System { return &System{db: db} }

// Ping reports whether the database is reachable.
func (r *System) Ping(ctx context.Context) error { return r.db.PingContext(ctx) }

// SnapshotTo writes a consistent copy of the database to path while it stays in use.
func (r *System) SnapshotTo(ctx context.Context, path string) error {
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	return nil
}
