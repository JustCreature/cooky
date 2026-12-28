package repo

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// WithoutInfo returns products that nobody has explained yet in a language, or that had another name then.
func (r *Products) WithoutInfo(ctx context.Context, language string, most int) ([]domain.Product, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Product, error) {
		var p domain.Product
		return p, rows.Scan(&p.ID, &p.Name)
	}, "SELECT id, name FROM fridge_products WHERE info_about <> ? || ': ' || name ORDER BY id DESC LIMIT ?", language, most)
}

// SetInfo stores what a product is, unless it was deleted or renamed meanwhile.
func (r *Products) SetInfo(ctx context.Context, p domain.Product, language string) error {
	if _, err := r.db.ExecContext(ctx, "UPDATE fridge_products SET additional_info = ?, info_about = ? || ': ' || name WHERE id = ? AND name = ?",
		p.Info, language, p.ID, p.Name); err != nil {
		return fmt.Errorf("store what a product is: %w", err)
	}
	return nil
}
