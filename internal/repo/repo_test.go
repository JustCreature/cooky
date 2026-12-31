package repo_test

import (
	"database/sql"
	"errors"
	"fmt"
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
	if _, err := products.Create(t.Context(), draft, domain.Origin{Source: domain.SourceManual}); err != nil {
		t.Fatal(err)
	}
	if _, err := products.Create(t.Context(), draft, domain.Origin{Source: domain.SourceManual}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("create = %v, want a conflict", err)
	}
	other := draft
	other.Barcode = ""
	id, err := products.Create(t.Context(), other, domain.Origin{Source: domain.SourceManual})
	if err != nil {
		t.Fatal(err)
	}
	if err := products.Update(t.Context(), id, draft, domain.Origin{Source: domain.SourceManual}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("update = %v, want a conflict", err)
	}
}

// oldDatabase creates a database as an earlier version of the app left it, with some rows, and returns its path.
func oldDatabase(t *testing.T, version int, rows string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kitchen.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) < version {
		t.Fatalf("migrations = %v, %v", files, err)
	}
	for _, file := range files[:version] {
		script, err := os.ReadFile(file) //nolint:gosec // our own migrations
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(t.Context(), string(script)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
	if _, err := old.ExecContext(t.Context(), fmt.Sprintf("PRAGMA user_version = %d;", version)+rows); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// A database from before migration 006 has products and diary entries that nobody rated.
func TestOldCaloriesGetAnOrigin(t *testing.T) {
	path := oldDatabase(t, 5, `
		INSERT INTO fridge_products (id, name, source, kcal_100g, carbs_100g) VALUES
			(1, 'typed', 'manual', 40, 10), (2, 'good', 'off', 40, 10), (3, 'bad', 'off', 400, 10), (4, 'seen', 'gemini', 40, 10), (5, 'bought', 'shopping', 0, 0);
		INSERT INTO macro_logs (log_date, person, entry_name, product_id, grams_or_portion, kcal, protein, fat, carbs) VALUES
			('2026-12-25', 'me', 'good', 2, '100 g', 40, 0, 0, 10), ('2026-12-25', 'me', 'dish', NULL, '50%', 300, 0, 0, 10), ('2026-12-25', 'me', 'typed', NULL, '', 80, 0, 0, 10);`)
	conn := open(t, path)
	for table, want := range map[string]string{
		"SELECT name AS n, * FROM fridge_products":  "typed manual 100, good off 95, bad off 60, seen estimate -1, bought shopping -1",
		"SELECT entry_name AS n, * FROM macro_logs": "good off 95, dish mixed -1, typed manual 100",
	} {
		var got string
		if err := conn.QueryRowContext(t.Context(),
			"SELECT group_concat(n || ' ' || source || ' ' || coalesce(confidence, -1), ', ' ORDER BY id) FROM ("+table+")").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %s, want %s", table, got, want)
		}
	}
}

func TestQueueingARecipe(t *testing.T) {
	media := repo.NewMedia(open(t, filepath.Join(t.TempDir(), "kitchen.db")))
	id, err := media.Create(t.Context(), domain.MediaDrop{Platform: domain.PlatformYouTube, URL: "https://www.youtube.com/watch?v=x", Download: domain.DownloadNone})
	if err != nil {
		t.Fatal(err)
	}
	if err := media.QueueRecipe(t.Context(), id); err != nil {
		t.Errorf("first = %v", err)
	}
	if err := media.QueueRecipe(t.Context(), id); !errors.Is(err, repo.ErrRecipeQueued) {
		t.Errorf("second = %v, want already queued", err)
	}
	if err := media.QueueRecipe(t.Context(), id+1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a deleted video = %v, want not found", err)
	}
}

// Before migration 010, every new recipe was "planned" and filled the shopping list.
func TestOldRecipesArePlannedWhileTheirGoodsAreOnTheList(t *testing.T) {
	conn := open(t, oldDatabase(t, 9, `
		INSERT INTO recipes (id, title, status, steps_json) VALUES (1, 'waiting', 'planned', '[]'), (2, 'bought', 'planned', '[]'), (3, 'eaten', 'cooked', '[]');
		INSERT INTO recipe_ingredients (recipe_id, name, amount) VALUES (1, 'Eggs', 2);
		INSERT INTO shopping_items (recipe_id, name, is_bought) VALUES (1, 'Eggs', 0), (2, 'Milk', 1), (NULL, 'Foil', 0);`))
	for query, want := range map[string]string{
		"SELECT group_concat(title || ' ' || is_planned || is_cooked, ', ' ORDER BY id) FROM recipes":        "waiting 10, bought 00, eaten 01",
		"SELECT group_concat(name || ' ' || coalesce(recipe_id, '-'), ', ' ORDER BY id) FROM shopping_items": "Eggs 1, Milk -, Foil -",
		"SELECT group_concat(name || ' ' || recipe_id, ', ') FROM recipe_ingredients":                        "Eggs 1", // dropping a column must not touch what refers to the table
	} {
		var got string
		if err := conn.QueryRowContext(t.Context(), query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}
}

// Before migration 016, the people were called "me" and "wife", and had goals for calories and grams at once.
func TestOldPeopleKeepTheirDiaryAndCalories(t *testing.T) {
	conn := open(t, oldDatabase(t, 15, `
		UPDATE household_profiles SET kcal_goal = 1500 WHERE person = 'me';
		UPDATE household_profiles SET kcal_goal = 1200, display_name = 'Sam' WHERE person = 'wife';
		INSERT INTO fridge_products (id, name) VALUES (7, 'Cheese');
		INSERT INTO macro_logs (id, log_date, person, meal_type, entry_name, product_id, grams_or_portion, kcal, protein, fat, carbs, logged_at, source, confidence, taken_grams, eaten_grams) VALUES
			(3, '2026-12-25', 'wife', 'lunch', 'Cheese', 7, '50 g', 1, 2, 3, 4, '2026-12-25 12:00:00', 'off', 95, 30, 50), (5, '2026-12-26', 'me', 'snack', 'Tea', NULL, NULL, 0, 0, 0, 0, '2026-12-26 12:00:00', 'manual', NULL, 0, 0);`))
	for query, want := range map[string]string{
		"SELECT group_concat(concat_ws(' ', person, display_name, name_asked, goal_by, kcal_goal, protein_goal_g, fat_goal_g, carbs_goal_g), ', ' ORDER BY person) FROM household_profiles":                                                                                                 "person1  0 calories 1500 0 0 0, person2 Sam 0 calories 1200 0 0 0",
		"SELECT group_concat(concat_ws(' ', id, log_date, person, meal_type, entry_name, coalesce(product_id, '-'), coalesce(grams_or_portion, '-'), kcal, protein, fat, carbs, logged_at, source, coalesce(confidence, '-'), taken_grams, eaten_grams), ', ' ORDER BY id) FROM macro_logs": "3 2026-12-25 person2 lunch Cheese 7 50 g 1.0 2.0 3.0 4.0 2026-12-25 12:00:00 off 95 30.0 50.0, 5 2026-12-26 person1 snack Tea - - 0.0 0.0 0.0 0.0 2026-12-26 12:00:00 manual - 0.0 0.0",
		"SELECT count(*) FROM sqlite_master WHERE name = 'idx_macro_logs_date_person' OR name LIKE 'new%'":                                                                                                                                                                                  "1",
	} {
		var got string
		if err := conn.QueryRowContext(t.Context(), query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}
	if _, err := conn.ExecContext(t.Context(), "DELETE FROM fridge_products"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, conn, "SELECT count(*) FROM macro_logs WHERE product_id IS NULL"); n != 2 {
		t.Errorf("%d entries without a product, want 2", n)
	}
}

// Before migration 021, the diary only knew the sum of a dish. Entries with values that somebody has typed since then stay without parts.
func TestOldDishesGetTheirParts(t *testing.T) {
	conn := open(t, oldDatabase(t, 20, `
		INSERT INTO fridge_products (id, name) VALUES (7, 'Noodles');
		INSERT INTO recipes (id, title, steps_json) VALUES (3, 'Ramen', '[]');
		INSERT INTO cooking_sessions (id, recipe_id, status) VALUES (4, 3, 'completed'), (6, 3, 'completed');
		INSERT INTO session_ingredients (session_id, product_id, name, grams_used, kcal, protein, fat, carbs, source, confidence) VALUES
			(4, 7, 'Noodles', 200, 700, 20, 2, 140, 'off', 95), (4, NULL, 'Eggs', 120, 180, 15, 12, 1, 'manual', 100), (6, 7, 'Noodles', 100, 350, 10, 1, 70, 'off', 95);
		INSERT INTO macro_logs (id, log_date, person, entry_name, session_id, grams_or_portion, kcal, protein, fat, carbs) VALUES
			(1, '2026-12-25', 'person1', 'Ramen', 4, '65%', 572, 1, 2, 3), (2, '2026-12-25', 'person2', 'Ramen', 4, '35%', 100, 1, 2, 3),
			(3, '2026-12-26', 'person1', 'Ramen', 6, 'a bowl', 350, 1, 2, 3), (4, '2026-12-26', 'person1', 'Tea', NULL, NULL, 0, 0, 0, 0);`))
	for query, want := range map[string]string{
		"SELECT group_concat(concat_ws(' ', id, coalesce(dish_id, '-'), portion, kcal), ', ' ORDER BY id) FROM macro_logs":                          "1 4 0.65 572.0, 2 - 0.0 100.0, 3 - 0.0 350.0, 4 - 0.0 0.0",
		"SELECT group_concat(concat_ws(' ', id, recipe_id, cooked_on), ', ') FROM dishes":                                                           "4 3 2026-12-25",
		"SELECT group_concat(concat_ws(' ', dish_id, coalesce(product_id, '-'), name, grams, taken_grams, kcal), ', ' ORDER BY id) FROM dish_parts": "4 7 Noodles 200.0 0.0 700.0, 4 - Eggs 120.0 0.0 180.0",
	} {
		var got string
		if err := conn.QueryRowContext(t.Context(), query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}
}

// Before migration 028, nobody knew which dishes were only logged. Their food is gone, so they count as cooked.
func TestOldDishesCountAsCooked(t *testing.T) {
	conn := open(t, oldDatabase(t, 26, `
		INSERT INTO dishes (id, cooked_on) VALUES (4, '2026-12-25');
		INSERT INTO dish_parts (dish_id, name, grams, kcal, protein, fat, carbs, source, confidence) VALUES (4, 'Noodles', 200, 700, 20, 2, 140, 'off', 95), (4, 'Miso', 20, 0, 0, 0, 0, 'shopping', NULL);
		INSERT INTO macro_logs (id, log_date, person, entry_name, dish_id, portion, kcal, protein, fat, carbs) VALUES (1, '2026-12-25', 'person1', 'Ramen', 4, 1, 700, 20, 2, 140);`))
	macros := repo.NewMacros(conn)
	receipt, err := macros.Correct(t.Context(), 1, func(*domain.MacroEntry) error { return nil })
	if err != nil || !receipt.Dish.Cooked || len(receipt.Missing) != 1 || receipt.Missing[0].Name != "Miso" || receipt.Missing[0].Reason != "nutrition" {
		t.Errorf("an old dish = %+v, %v", receipt, err)
	}
	if _, err := macros.Delete(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, conn, "SELECT count(*) FROM dishes"); n != 1 {
		t.Errorf("%d dishes without a diary entry, want 1", n)
	}
}

// Nobody knows the fiber of what was eaten before migration 025.
func TestOldFoodHasUnknownFiber(t *testing.T) {
	conn := open(t, oldDatabase(t, 24, `
		INSERT INTO fridge_products (id, name, kcal_100g) VALUES (7, 'Noodles', 350);
		INSERT INTO macro_logs (log_date, person, entry_name, kcal, protein, fat, carbs) VALUES ('2026-12-25', 'person1', 'Ramen', 572, 1, 2, 3);`))
	var got string
	if err := conn.QueryRowContext(t.Context(), `SELECT concat_ws(' ', fiber, fiber_unknown_kcal, (SELECT coalesce(fiber_100g, 'unknown') FROM fridge_products)) FROM macro_logs`).Scan(&got); err != nil || got != "0.0 572.0 unknown" {
		t.Errorf("old food = %q, %v", got, err)
	}
}

func TestOldPackagesOfPiecesSayHowManyThereAre(t *testing.T) {
	conn := open(t, oldDatabase(t, 26, `
		INSERT INTO fridge_products (name, default_unit, grams_per_piece, package_quantity) VALUES ('Eggs', 'pcs', 60, 10), ('Lemons', 'pcs', 85, NULL), ('Rice', 'g', NULL, 1000);`))
	products, err := repo.NewProducts(conn).List(t.Context())
	if err != nil || len(products) != 3 {
		t.Fatalf("products = %+v, %v", products, err)
	}
	if eggs := products[0]; eggs.Pieces == nil || *eggs.Pieces != 10 || products[1].Pieces != nil || products[2].Pieces != nil {
		t.Errorf("products = %+v, want 10 eggs in a package, and nothing about the others", products)
	}
}

// Before migration 029, a product had one picture, and nobody had chosen it.
func TestOldPicturesAreTheFirstPhotos(t *testing.T) {
	conn := open(t, oldDatabase(t, 28, `
		INSERT INTO fridge_products (id, name, category, default_unit, stock_status, kcal_100g, protein_100g, fat_100g, carbs_100g, image_path)
			VALUES (1, 'Miso', 'pantry', 'g', 'have', 198, 12, 6, 26, 'a.jpg'), (2, 'Rice', 'pantry', 'g', 'have', 350, 7, 1, 78, NULL);`))
	products := repo.NewProducts(conn)
	if photos, err := products.Photos(t.Context(), 1); err != nil || len(photos) != 1 || photos[0].Name != "a.jpg" || !photos[0].IsMain {
		t.Errorf("photos = %+v, %v", photos, err)
	}
	for _, photo := range []string{"b.jpg", "c.jpg"} {
		if err := products.AddPhoto(t.Context(), 1, photo, []byte{1}, domain.PhotoOfFront); err != nil {
			t.Fatal(err)
		}
	}
	if miso, err := products.Get(t.Context(), 1); err != nil || miso.Image != "b.jpg" || miso.Photos != 3 {
		t.Errorf("miso = %+v, %v, want the first front of the package", miso, err)
	}
	if rice, err := products.Get(t.Context(), 2); err != nil || rice.Photos != 0 {
		t.Errorf("rice = %+v, %v", rice, err)
	}
}
