package repo_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/repo"
)

func open(t *testing.T, path string) *sql.DB {
	t.Helper()
	conn, err := repo.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func count(t *testing.T, conn *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := conn.QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestReopenKeepsDataAndDoesNotMigrateTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "kitchen.db")
	first := open(t, path)
	if _, err := first.ExecContext(t.Context(), "INSERT INTO home_items (type, title) VALUES ('task', 'Buy miso')"); err != nil {
		t.Fatal(err)
	}
	_ = first.Close()

	second := open(t, path)
	if n := count(t, second, "SELECT count(*) FROM home_items"); n != 1 {
		t.Errorf("home_items = %d, want 1", n)
	}
	if n := count(t, second, "SELECT count(*) FROM household_profiles"); n != 2 {
		t.Errorf("profiles = %d, want 2", n)
	}
}

func TestPathMayContainURICharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "what? 100%25 #1", "kitchen.db")
	conn := open(t, path)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("database is not where it should be: %v", err)
	}
	if n := count(t, conn, "SELECT count(*) FROM pragma_journal_mode WHERE journal_mode = 'wal'"); n != 1 {
		t.Error("settings after the path were ignored")
	}
}

func TestSchemaEnforcesItsRules(t *testing.T) {
	conn := open(t, filepath.Join(t.TempDir(), "kitchen.db"))
	if _, err := conn.ExecContext(t.Context(), "INSERT INTO recipes (id, title, steps_json) VALUES (1, 'Ramen', '[]')"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), "INSERT INTO cooking_sessions (recipe_id) VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	for name, stmt := range map[string]string{
		"foreign keys are on":     "INSERT INTO cooking_sessions (recipe_id, status) VALUES (99, 'completed')",
		"one active session only": "INSERT INTO cooking_sessions (recipe_id) VALUES (1)",
		"stock has three states":  "INSERT INTO fridge_products (name, stock_status) VALUES ('Tofu', '300g')",
	} {
		if _, err := conn.ExecContext(t.Context(), stmt); err == nil {
			t.Errorf("%s: statement was accepted", name)
		}
	}
}

// The service looks for the barcode first, but two people can save at the same time.
func TestTakenBarcodeIsAConflict(t *testing.T) {
	products := repo.NewProducts(open(t, filepath.Join(t.TempDir(), "kitchen.db")))
	draft := domain.ProductDraft{Name: "Tofu", Barcode: "4012345678901", Category: "protein", StockStatus: domain.StockHave, DefaultUnit: "g"}
	if _, err := products.Create(t.Context(), draft, domain.SourceManual); err != nil {
		t.Fatal(err)
	}
	if _, err := products.Create(t.Context(), draft, domain.SourceManual); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("create = %v, want a conflict", err)
	}
	other := draft
	other.Barcode = ""
	id, err := products.Create(t.Context(), other, domain.SourceManual)
	if err != nil {
		t.Fatal(err)
	}
	if err := products.Update(t.Context(), id, draft, domain.SourceManual); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("update = %v, want a conflict", err)
	}
}
