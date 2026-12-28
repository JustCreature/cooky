package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// WithoutInfo returns products that nobody has explained yet in a language, that had another name then, or whose fiber nobody has looked for.
func (r *Products) WithoutInfo(ctx context.Context, language string, most int) ([]domain.Product, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.Product, error) {
		var p domain.Product
		return p, rows.Scan(productFields(&p)...)
	}, "SELECT "+productColumns+` FROM fridge_products WHERE info_about <> ? || ': ' || name
		OR fiber_100g IS NULL AND fiber_source IS NULL AND source <> 'shopping' AND kcal_100g > 0 ORDER BY id DESC LIMIT ?`, language, most)
}

// SetInfo stores what a product is, unless it was deleted or renamed meanwhile. Its estimate of the fiber only counts when nobody knows better.
func (r *Products) SetInfo(ctx context.Context, p domain.Product, language string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE fridge_products SET additional_info = ?1, info_about = ?2 || ': ' || name,
		fiber_source = iif(fiber_100g IS NULL AND source <> 'shopping', 'estimate', fiber_source),
		fiber_100g = iif(source <> 'shopping', coalesce(fiber_100g, ?3), fiber_100g)
		WHERE id = ?4 AND name = ?5`, p.Info, language, p.Fiber, p.ID, p.Name); err != nil {
		return fmt.Errorf("store what a product is: %w", err)
	}
	now, err := oneProduct(ctx, tx, "id = ?", p.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := refreshUsed(ctx, tx, now.ID, now.ProductDraft, now.Origin); err != nil {
		return err
	}
	return tx.Commit()
}
