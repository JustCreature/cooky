package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// Shopping stores the shopping list.
type Shopping struct{ db *sql.DB }

// NewShopping returns a Shopping repo.
func NewShopping(db *sql.DB) *Shopping { return &Shopping{db: db} }

// List returns all items, open ones first, grouped by where they are in the shop.
func (r *Shopping) List(ctx context.Context) ([]domain.ShoppingItem, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.ShoppingItem, error) {
		var i domain.ShoppingItem
		return i, rows.Scan(&i.ID, &i.RecipeID, &i.RecipeTitle, &i.ProductID, &i.Name, &i.Quantity, &i.StoreCategory, &i.IsBought)
	}, `SELECT i.id, i.recipe_id, coalesce(r.title, ''), i.product_id, i.name, coalesce(i.quantity_text, ''), i.store_category, i.is_bought
		FROM shopping_items i LEFT JOIN recipes r ON r.id = i.recipe_id
		ORDER BY i.is_bought, i.store_category, i.name COLLATE NOCASE, i.id`)
}

// Add puts an item on the list and returns its id.
func (r *Shopping) Add(ctx context.Context, item domain.ShoppingItem) (int64, error) {
	return insertShopping(ctx, r.db, item)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func insertShopping(ctx context.Context, q rowQuerier, i domain.ShoppingItem) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `INSERT INTO shopping_items (recipe_id, product_id, name, quantity_text, store_category)
		VALUES (?, ?, ?, ?, ?) RETURNING id`, i.RecipeID, i.ProductID, i.Name, i.Quantity, i.StoreCategory).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create shopping item: %w", err)
	}
	return id, nil
}

// Buy checks items off and restocks their products, all or nothing.
func (r *Shopping) Buy(ctx context.Context, purchases []domain.Purchase) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range purchases {
		if p.ProductID == nil {
			id, err := insertProduct(ctx, tx, p.Product, domain.Origin{Source: domain.SourceShopping})
			if err != nil {
				return err
			}
			p.ProductID = &id
		} else if _, err := tx.ExecContext(ctx, setStock, domain.StockHave, *p.ProductID); err != nil {
			return fmt.Errorf("restock product: %w", err)
		}
		for _, item := range p.ItemIDs {
			var name string
			err := tx.QueryRowContext(ctx, "UPDATE shopping_items SET is_bought = 1, product_id = ? WHERE id = ? RETURNING name", *p.ProductID, item).Scan(&name)
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("check off shopping item: %w", err)
			}
			// The package can have another name than the list or the recipe, which should find it next time.
			if err := errors.Join(connectWaiting(ctx, tx, *p.ProductID, name), learnName(ctx, tx, *p.ProductID, name)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// PutBack marks bought items as still needed, all or nothing.
func (r *Shopping) PutBack(ctx context.Context, ids ...int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		if err := mustAffect(tx.ExecContext(ctx, "UPDATE shopping_items SET is_bought = 0 WHERE id = ?", id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Delete removes an item.
func (r *Shopping) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM shopping_items WHERE id = ?", id))
}

// DeleteBought removes everything that is checked off.
func (r *Shopping) DeleteBought(ctx context.Context) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM shopping_items WHERE is_bought = 1"); err != nil {
		return fmt.Errorf("clear shopping list: %w", err)
	}
	return nil
}
