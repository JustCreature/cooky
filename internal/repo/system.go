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

// picturesInUse lists every column that holds the name of an uploaded picture. New columns must be added here,
// because pictures that are missing in the answer are deleted.
const picturesInUse = `SELECT name FROM (
	SELECT image_path AS name FROM fridge_products
	UNION SELECT name FROM product_photos
	UNION SELECT image_path FROM recipes
	UNION SELECT thumbnail_path FROM media_drops
	UNION SELECT photo_path FROM memory_notes
	UNION SELECT photo_path FROM store_aisles
) WHERE name <> ''`

// PicturesInUse returns the names of all uploaded pictures that something refers to.
func (r *System) PicturesInUse(ctx context.Context) ([]string, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (string, error) {
		var name string
		return name, rows.Scan(&name)
	}, picturesInUse)
}

// SnapshotTo writes a consistent copy of the database to path while it stays in use.
func (r *System) SnapshotTo(ctx context.Context, path string) error {
	if _, err := r.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	return nil
}
