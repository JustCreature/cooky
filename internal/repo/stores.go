package repo

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/JustCreature/cooky/internal/domain"
)

// Stores stores the maps of supermarkets.
type Stores struct{ db *sql.DB }

// NewStores returns a Stores repo.
func NewStores(db *sql.DB) *Stores { return &Stores{db: db} }

// List returns all stores with their aisles in walking order.
func (r *Stores) List(ctx context.Context) ([]domain.Store, error) {
	stores, err := collect(ctx, r.db, func(rows *sql.Rows) (domain.Store, error) {
		s := domain.Store{Aisles: []domain.Aisle{}}
		return s, rows.Scan(&s.ID, &s.Name)
	}, "SELECT id, name FROM stores ORDER BY name")
	if err != nil {
		return nil, err
	}
	for i := range stores {
		stores[i].Aisles, err = collect(ctx, r.db, func(rows *sql.Rows) (domain.Aisle, error) {
			var a domain.Aisle
			return a, rows.Scan(&a.ID, &a.Name, &a.Goods, &a.Photo)
		}, "SELECT id, name, goods, photo_path FROM store_aisles WHERE store_id = ? ORDER BY position, id", stores[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return stores, nil
}

// Ensure returns the id of the store with this name and creates it when it is new.
func (r *Stores) Ensure(ctx context.Context, name string) (int64, error) {
	var id int64
	// The update changes nothing, but makes RETURNING work for a store that exists.
	err := r.db.QueryRowContext(ctx, "INSERT INTO stores (name) VALUES (?) ON CONFLICT (name) DO UPDATE SET name = name RETURNING id", name).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("save store: %w", err)
	}
	return id, nil
}

// Delete removes a store with everything that belongs to it.
func (r *Stores) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM stores WHERE id = ?", id))
}

// AddAisle puts an aisle at the end of the way through a store.
func (r *Stores) AddAisle(ctx context.Context, store int64, a domain.Aisle) error {
	return r.change(ctx, store, func(tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, `INSERT INTO store_aisles (store_id, position, name, goods, photo_path)
			SELECT id, (SELECT coalesce(max(position), 0) + 1 FROM store_aisles WHERE store_id = stores.id), ?, ?, ? FROM stores WHERE id = ?`,
			a.Name, a.Goods, a.Photo, store))
	})
}

// DeleteAisle removes an aisle.
func (r *Stores) DeleteAisle(ctx context.Context, store, aisle int64) error {
	return r.change(ctx, store, func(tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM store_aisles WHERE id = ? AND store_id = ?", aisle, store))
	})
}

// change also forgets where the items are, because another aisle may fit better now.
func (r *Stores) change(ctx context.Context, store int64, do func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change store: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := do(tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM store_items WHERE store_id = ?", store); err != nil {
		return fmt.Errorf("change store: %w", err)
	}
	return tx.Commit()
}

// Swap exchanges the places of two aisles.
func (r *Stores) Swap(ctx context.Context, store, a, b int64) error {
	// The old positions are read first: an UPDATE would already see the new position of the other row.
	return mustAffect(r.db.ExecContext(ctx, `WITH old AS MATERIALIZED (
			SELECT id, position FROM store_aisles WHERE store_id = ?1 AND id IN (?2, ?3))
		UPDATE store_aisles SET position = old.position FROM old
		WHERE store_aisles.store_id = ?1 AND store_aisles.id IN (?2, ?3) AND old.id <> store_aisles.id`, store, a, b))
}

// Places returns the known aisle of each item. Aisle 0 means that the store has no place for it.
func (r *Stores) Places(ctx context.Context, store int64) (map[string]int64, error) {
	type place struct {
		item  string
		aisle int64
	}
	list, err := collect(ctx, r.db, func(rows *sql.Rows) (place, error) {
		var p place
		return p, rows.Scan(&p.item, &p.aisle)
	}, "SELECT item, coalesce(aisle_id, 0) FROM store_items WHERE store_id = ?", store)
	places := make(map[string]int64, len(list))
	for _, p := range list {
		places[p.item] = p.aisle
	}
	return places, err
}

// SavePlaces remembers the aisles of items. It fails with ErrConflict when the store has other aisles
// by now, because the places were chosen from the old ones.
func (r *Stores) SavePlaces(ctx context.Context, store domain.Store, places map[string]int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save item places: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now, err := collect(ctx, tx, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, rows.Scan(&id)
	}, "SELECT id FROM store_aisles WHERE store_id = ? ORDER BY id", store.ID)
	if err != nil {
		return err
	}
	before := make([]int64, 0, len(store.Aisles))
	for _, a := range store.Aisles {
		before = append(before, a.ID)
	}
	slices.Sort(before) // walking in another order does not move the goods
	if !slices.Equal(before, now) {
		return fmt.Errorf("%w: the aisles have changed", domain.ErrConflict)
	}
	for item, aisle := range places {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO store_items (store_id, item, aisle_id) VALUES (?, ?, nullif(?, 0))", store.ID, item, aisle); err != nil {
			return fmt.Errorf("save item places: %w", err)
		}
	}
	return tx.Commit()
}
