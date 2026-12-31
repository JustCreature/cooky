package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

const productColumns = `id, coalesce(barcode, ''), name, category, stock_status, default_unit, grams_per_piece,
	kcal_100g, protein_100g, fat_100g, carbs_100g, fiber_100g, iif(fiber_100g IS NULL, '', coalesce(fiber_source, '')), source, confidence, quantity, package_quantity, pieces_per_package, in_packages,
	coalesce(image_path, ''), (SELECT count(*) FROM product_photos p WHERE p.product_id = fridge_products.id), updated_at, additional_info,
	coalesce((SELECT group_concat(n.name, char(10)) FROM product_names n WHERE n.product_id = fridge_products.id), '')`

// Products stores what is in the fridge and pantry.
type Products struct{ db *sql.DB }

// NewProducts returns a Products repo.
func NewProducts(db *sql.DB) *Products { return &Products{db: db} }

func productFields(p *domain.Product) []any {
	return []any{
		&p.ID, &p.Barcode, &p.Name, &p.Category, &p.StockStatus, &p.DefaultUnit, &p.GramsPerPiece,
		&p.Kcal, &p.Protein, &p.Fat, &p.Carbs, &p.Fiber, &p.FiberSource, &p.Source, &p.Confidence, &p.Quantity, &p.Package, &p.Pieces, &p.InPackages, &p.Image, &p.Photos, &p.UpdatedAt, &p.Info,
		(*lines)(&p.OtherNames),
	}
}

// lines reads a text with one entry per line.
type lines []string

func (l *lines) Scan(value any) error {
	joined, ok := value.(string)
	if !ok {
		return fmt.Errorf("read lines from %T", value)
	}
	*l = nil
	if joined != "" {
		*l = strings.Split(joined, "\n")
	}
	return nil
}

// LearnName remembers another name of a product, and connects what was waiting for it.
func (r *Products) LearnName(ctx context.Context, id int64, name string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := errors.Join(learnName(ctx, tx, id, name), connectWaiting(ctx, tx, id, name)); err != nil {
		return err
	}
	return tx.Commit()
}

func learnName(ctx context.Context, db execer, id int64, name string) error {
	name = strings.ToLower(strings.Join(strings.Fields(name), " "))
	if name == "" {
		return nil
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO product_names (name, product_id) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET product_id = excluded.product_id`, name, id); err != nil {
		return fmt.Errorf("remember product name: %w", err)
	}
	return nil
}

// List returns all products by name.
func (r *Products) List(ctx context.Context) ([]domain.Product, error) {
	return allProducts(ctx, r.db)
}

func allProducts(ctx context.Context, q querier) ([]domain.Product, error) {
	return collect(ctx, q, func(rows *sql.Rows) (domain.Product, error) {
		var p domain.Product
		return p, rows.Scan(productFields(&p)...)
	}, "SELECT "+productColumns+" FROM fridge_products ORDER BY name COLLATE NOCASE, id")
}

// Get returns one product.
func (r *Products) Get(ctx context.Context, id int64) (domain.Product, error) {
	return r.one(ctx, "id = ?", id)
}

// ByBarcode returns the product with this barcode.
func (r *Products) ByBarcode(ctx context.Context, barcode string) (domain.Product, error) {
	return r.one(ctx, "barcode = ?", barcode)
}

func (r *Products) one(ctx context.Context, where string, arg any) (domain.Product, error) {
	return oneProduct(ctx, r.db, where, arg)
}

// oneProduct is for use inside a transaction, too.
func oneProduct(ctx context.Context, q querier, where string, arg any) (domain.Product, error) {
	var p domain.Product
	err := q.QueryRowContext(ctx, "SELECT "+productColumns+" FROM fridge_products WHERE "+where, arg).Scan(productFields(&p)...)
	if errors.Is(err, sql.ErrNoRows) {
		return p, domain.ErrNotFound
	}
	if err != nil {
		return p, fmt.Errorf("read product: %w", err)
	}
	return p, nil
}

// Create stores a product and returns its id. Its picture comes with AddPhoto.
func (r *Products) Create(ctx context.Context, d domain.ProductDraft, o domain.Origin) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := insertProduct(ctx, tx, d, o)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// insertProduct stores a product and connects what was waiting for it.
func insertProduct(ctx context.Context, tx *sql.Tx, d domain.ProductDraft, o domain.Origin) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO fridge_products
		(barcode, name, category, stock_status, default_unit, grams_per_piece, kcal_100g, protein_100g, fat_100g, carbs_100g,
		fiber_100g, fiber_source, source, confidence, quantity, package_quantity, pieces_per_package, in_packages)
		VALUES (nullif(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?, ?) RETURNING id`,
		d.Barcode, d.Name, d.Category, d.StockStatus, d.DefaultUnit, d.GramsPerPiece,
		d.Kcal, d.Protein, d.Fat, d.Carbs, d.Fiber, d.FiberSource, o.Source, o.Confidence, d.Quantity, d.Package, d.Pieces, d.InPackages).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create product: %w", barcodeTaken(err))
	}
	return id, connectWaiting(ctx, tx, id, d.Name)
}

// connectWaiting connects ingredients and shopping items that were waiting for a product with this name.
func connectWaiting(ctx context.Context, tx *sql.Tx, id int64, name string) error {
	for _, table := range []string{"recipe_ingredients", "shopping_items"} {
		waiting, err := collect(ctx, tx, func(rows *sql.Rows) (string, error) {
			var wanted string
			return wanted, rows.Scan(&wanted)
		}, "SELECT DISTINCT name FROM "+table+" WHERE product_id IS NULL")
		if err != nil {
			return err
		}
		for _, wanted := range waiting {
			if !domain.Fulfils(name, wanted) {
				continue
			}
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET product_id = ? WHERE product_id IS NULL AND name = ?", id, wanted); err != nil { //nolint:gosec // fixed table names
				return fmt.Errorf("connect product to %s: %w", table, err)
			}
		}
	}
	return nil
}

// barcodeTaken explains the only unique column. The service checks it too, but two people can save at the same time.
func barcodeTaken(err error) error {
	if isUnique(err) {
		return fmt.Errorf("%w: another product already has this barcode", domain.ErrConflict)
	}
	return err
}

// Update replaces everything people can enter about a product, without its pictures.
func (r *Products) Update(ctx context.Context, id int64, d domain.ProductDraft, o domain.Origin) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := mustAffect(tx.ExecContext(ctx, `UPDATE fridge_products SET barcode = nullif(?, ''), name = ?, category = ?,
		stock_status = ?, default_unit = ?, grams_per_piece = ?, kcal_100g = ?, protein_100g = ?, fat_100g = ?, carbs_100g = ?,
		fiber_100g = ?, fiber_source = nullif(?, ''), source = ?, confidence = ?, quantity = ?, package_quantity = ?, pieces_per_package = ?, in_packages = ?, updated_at = CURRENT_TIMESTAMP,
		additional_info = iif(name = ?, additional_info, '') WHERE id = ?`, // under another name, it is probably something else
		d.Barcode, d.Name, d.Category, d.StockStatus, d.DefaultUnit, d.GramsPerPiece,
		d.Kcal, d.Protein, d.Fat, d.Carbs, d.Fiber, d.FiberSource, o.Source, o.Confidence, d.Quantity, d.Package, d.Pieces, d.InPackages, d.Name, id)); err != nil {
		return barcodeTaken(err)
	}
	if err := connectWaiting(ctx, tx, id, d.Name); err != nil {
		return err
	}
	if err := refreshUsed(ctx, tx, id, d, o); err != nil {
		return err
	}
	return tx.Commit()
}

// refreshUsed recalculates what a product adds to the dish on the stove, because its nutrition is often entered after
// cooking started. Finished sessions and the diary keep what was known at the time.
func refreshUsed(ctx context.Context, tx *sql.Tx, id int64, d domain.ProductDraft, o domain.Origin) error {
	perGram := d.In(1)
	if _, err := tx.ExecContext(ctx, `UPDATE session_ingredients
		SET kcal = grams_used * ?, protein = grams_used * ?, fat = grams_used * ?, carbs = grams_used * ?,
			fiber = grams_used * ?, fiber_estimated = grams_used * ?, fiber_unknown_kcal = grams_used * ?,
			source = ?, confidence = ?
		WHERE product_id = ? AND session_id IN (SELECT id FROM cooking_sessions WHERE status = 'active')`,
		all(macroValues(perGram), o.Source, o.Confidence, id)...); err != nil {
		return fmt.Errorf("refresh used product: %w", err)
	}
	return nil
}

// ChangeStock changes how much of a product is left.
func (r *Products) ChangeStock(ctx context.Context, id int64, change func(*domain.ProductDraft)) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := changeStock(ctx, tx, id, change); err != nil {
		return err
	}
	return tx.Commit()
}

// changeStock reads and writes in one transaction, so that nothing gets lost when somebody shops while a dish is finished.
func changeStock(ctx context.Context, tx *sql.Tx, id int64, change func(*domain.ProductDraft)) error {
	var d domain.ProductDraft
	err := tx.QueryRowContext(ctx, "SELECT default_unit, grams_per_piece, stock_status, quantity, package_quantity FROM fridge_products WHERE id = ?", id).
		Scan(&d.DefaultUnit, &d.GramsPerPiece, &d.StockStatus, &d.Quantity, &d.Package)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read stock: %w", err)
	}
	change(&d)
	return mustAffect(tx.ExecContext(ctx, "UPDATE fridge_products SET stock_status = ?, quantity = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		d.StockStatus, d.Quantity, id))
}

// Delete removes a product. Recipes keep their ingredient lines.
func (r *Products) Delete(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, "DELETE FROM fridge_products WHERE id = ?", id))
}
