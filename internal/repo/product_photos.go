package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/JustCreature/cooky/internal/domain"
)

// Photos returns all photos of a product, the oldest first.
func (r *Products) Photos(ctx context.Context, productID int64) ([]domain.ProductPhoto, error) {
	return collect(ctx, r.db, func(rows *sql.Rows) (domain.ProductPhoto, error) {
		var p domain.ProductPhoto
		return p, rows.Scan(&p.ID, &p.Name, &p.Fingerprint, &p.AddedAt, &p.IsMain)
	}, `SELECT p.id, p.name, p.fingerprint, p.added_at, p.name = coalesce(f.image_path, '')
		FROM product_photos p JOIN fridge_products f ON f.id = p.product_id WHERE f.id = ? ORDER BY p.id`, productID)
}

// AddPhoto stores a photo of a product, or says that one which is there already fits better than somebody thought.
func (r *Products) AddPhoto(ctx context.Context, productID int64, name string, fingerprint []byte, fit domain.PhotoFit) error {
	return r.changePhotos(ctx, productID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO product_photos (product_id, name, fingerprint, fit) VALUES (?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET fit = max(fit, excluded.fit)`, productID, name, fingerprint, fit)
		return err
	})
}

// SetFingerprint remembers what a photo looks like that is older than its product knew that.
func (r *Products) SetFingerprint(ctx context.Context, photoID int64, fingerprint []byte) error {
	return mustAffect(r.db.ExecContext(ctx, "UPDATE product_photos SET fingerprint = ? WHERE id = ?", fingerprint, photoID))
}

// SetMainPhoto makes a photo the main picture, for good.
func (r *Products) SetMainPhoto(ctx context.Context, productID int64, name string) error {
	return r.changePhotos(ctx, productID, func(tx *sql.Tx) error {
		if err := mustAffect(tx.ExecContext(ctx, "UPDATE product_photos SET fit = ? WHERE product_id = ? AND name = ?", domain.PhotoOfFront, productID, name)); err != nil {
			return err
		}
		return mustAffect(tx.ExecContext(ctx, "UPDATE fridge_products SET image_path = ? WHERE id = ?", name, productID))
	})
}

// DeletePhoto removes a photo of a product. When it was the main picture, the next best one takes its place.
func (r *Products) DeletePhoto(ctx context.Context, productID int64, name string) error {
	return r.changePhotos(ctx, productID, func(tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM product_photos WHERE product_id = ? AND name = ?", productID, name))
	})
}

// changePhotos changes the photos of a product, and then makes sure that its main picture is the best of them. Among equally good ones, it stays what it was.
func (r *Products) changePhotos(ctx context.Context, productID int64, change func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := change(tx); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return err
		}
		return fmt.Errorf("change photos: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE fridge_products SET image_path = (SELECT p.name FROM product_photos p
		WHERE p.product_id = fridge_products.id AND p.fit > 0
		ORDER BY p.fit DESC, p.name = fridge_products.image_path DESC, p.id LIMIT 1) WHERE id = ?`, productID); err != nil {
		return fmt.Errorf("choose the main picture: %w", err)
	}
	return tx.Commit()
}
