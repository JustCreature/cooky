package app_test

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// fiber describes what is known about the fiber of a product: "4.9 off", or "unknown".
func fiber(d domain.ProductDraft) string {
	if d.Fiber == nil {
		return "unknown" + d.FiberSource
	}
	return fmt.Sprintf("%g %s", *d.Fiber, d.FiberSource)
}

// eatenFiber describes the fiber of all entries of today: "6 (6 estimated, 0 kcal unknown)".
func (k kitchen) eatenFiber(t *testing.T) string {
	t.Helper()
	var lines []string
	for _, e := range k.entries(t) {
		lines = append(lines, describeFiber(e.Macros))
	}
	return strings.Join(lines, "; ")
}

func describeFiber(m domain.Macros) string {
	tenth := func(v float64) float64 { return math.Round(v*10) / 10 }
	return fmt.Sprintf("%g (%g estimated, %g kcal unknown)", tenth(m.Fiber), tenth(m.FiberEstimated), tenth(m.FiberUnknown))
}

const fiberLabel = `{"found":true,"name":"Knäckebrot","barcode":"","category":"bakery","default_unit":"g","kcal_100g":350,"protein_100g":10,"fat_100g":2,"carbs_100g":60,
	"fiber_100g":%g,"fiber_basis":%q,"grams_per_piece":0,"basis":"label","confidence":97}`

func TestWhereFiberComesFrom(t *testing.T) {
	k := start(t)
	expect := func(when string, d domain.ProductDraft, want string) {
		t.Helper()
		if got := fiber(d); got != want {
			t.Errorf("%s: fiber = %q, want %q", when, got, want)
		}
	}
	k.remote.gemini.set("", down(500))
	expect("Open Food Facts", scan(t, k, misoCode).Draft, "4.9 off")
	expect("Open Food Facts without fiber", scan(t, k, bareCode).Draft, "unknown")
	k.remote.gemini.set(fmt.Sprintf(fiberLabel, 14.04, "label"), nil)
	expect("nutrition table", scan(t, k, "").Draft, "14 label")
	expect("only the table has values", scan(t, k, mysteryCode).Draft, "14 label")
	k.remote.gemini.set(fmt.Sprintf(fiberLabel, 14.0, "estimate"), nil)
	expect("table without fiber", scan(t, k, "").Draft, "14 estimate")

	// Better sources go before worse ones, also when the same thing is bought again.
	bread := product("Knäckebrot", "have")
	bread["source"], bread["confidence"], bread["fiber_100g"], bread["fiber_source"] = "label", 90, 12, "estimate"
	saved := k.addProduct(t, bread)
	bread["fiber_100g"], bread["fiber_source"] = 15, "label"
	expect("bought again with a table", k.addProduct(t, bread).ProductDraft, "15 label")
	bread["fiber_100g"], bread["fiber_source"] = 9, "estimate"
	expect("bought again with an estimate", k.addProduct(t, bread).ProductDraft, "15 label")
	path := fmt.Sprintf("/api/fridge/products/%d", saved.ID)
	delete(bread, "fiber_source")
	delete(bread, "fiber_100g")
	call[any](t, k, http.MethodPut, path, bread)
	expect("saved without fiber", k.known(t, "Knäckebrot").ProductDraft, "15 label")
	bread["fiber_100g"] = 0
	call[any](t, k, http.MethodPut, path, bread)
	expect("typed", k.known(t, "Knäckebrot").ProductDraft, "0 manual")
}

// When the other values of Open Food Facts are useless, the fiber belongs to the table that they come from instead.
func TestTheFiberBelongsToTheOtherValues(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(500))
	table := map[string]any{"kcal": 280, "protein": 15, "fat": 5, "carbs": 25, "fiber": 42}
	for name, barcode := range map[string]string{"only a name": fiberCode, "impossible": nonsenseCode, "fiber among the carbs": carbsCode} {
		k.log(t, map[string]any{"name": name, "amount": 50, "unit": "g", "barcode": barcode, "per_100g": table, "source": "label", "confidence": 90})
		if p := k.known(t, name); p.Source != "label" || p.Carbs != 25 || fiber(p.ProductDraft) != "42 label" {
			t.Errorf("%s: %s, %g g carbs, fiber %s, want the table", name, p.Source, p.Carbs, fiber(p.ProductDraft))
		}
	}
	k.log(t, map[string]any{"name": "Without a table", "amount": 50, "unit": "g", "barcode": misoCode})
	if got := fiber(k.known(t, "Without a table").ProductDraft); got != "4.9 off" {
		t.Errorf("Open Food Facts = %s", got)
	}
}

// 100 g of food have 100 g of everything together, and the carbs do not include the fiber.
func TestImpossibleFiber(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(500))
	if d := scan(t, k, carbsCode).Draft; d.Carbs != 65 || fiber(d) != "unknown" {
		t.Errorf("scanned = %g g carbs, fiber %s, want it to be unknown", d.Carbs, fiber(d))
	}
	bran := product("Bran", "have")
	bran["protein_100g"], bran["fat_100g"], bran["carbs_100g"], bran["fiber_100g"] = 8.3, 2.1, 70.2, 40
	if code, answer := k.send(t, http.MethodPost, "/api/fridge/products", bran); code != http.StatusUnprocessableEntity || !strings.Contains(string(answer), "without the fiber") {
		t.Errorf("typed = %d %s, want 422", code, answer)
	}
	// What only a model has guessed is no reason to refuse what people know.
	bran["fiber_source"] = "estimate"
	if got := fiber(k.addProduct(t, bran).ProductDraft); got != "20.4 estimate" {
		t.Errorf("estimated = %s, want what there is room for", got)
	}
	delete(bran, "fiber_100g")
	delete(bran, "fiber_source")
	bran["name"] = "Other bran"
	other := k.addProduct(t, bran)
	k.remote.gemini.set("", nil)
	k.remote.gemini.when("by the names on their packages", fmt.Sprintf(`{"products":[{"id":%d,"info":"bran","fiber_100g":40}]}`, other.ID))
	if err := k.app.Explain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := fiber(k.known(t, "Other bran").ProductDraft); got != "20.4 estimate" {
		t.Errorf("estimated later = %s, want what there is room for", got)
	}
}

// Most products came without fiber. Gemini estimates it in the background, together with what they are.
func TestMissingFiberIsEstimated(t *testing.T) {
	k := start(t)
	tofu, bought := k.addProduct(t, product("Tofu", "have")), product("Something", "have")
	bought["source"] = "shopping"
	other := k.addProduct(t, bought)
	k.remote.gemini.when("by the names on their packages", fmt.Sprintf(`{"products":[{"id":%d,"info":"tofu","fiber_100g":1.52},{"id":%d,"info":"?","fiber_100g":3}]}`, tofu.ID, other.ID))
	k.log(t, map[string]any{"product_id": tofu.ID, "amount": 100})
	if err := k.app.Explain(t.Context()); err != nil {
		t.Fatal(err)
	}
	k.log(t, map[string]any{"product_id": tofu.ID, "amount": 200})
	if got, want := k.eatenFiber(t), "0 (0 estimated, 144 kcal unknown); 3 (3 estimated, 0 kcal unknown)"; got != want {
		t.Errorf("diary = %s, want %s: what was eaten stays as it was", got, want)
	}
	if got := fiber(k.known(t, "Something").ProductDraft); got != "unknown" {
		t.Errorf("fiber of something without values = %s, want unknown", got)
	}
	if asked := k.remote.gemini.askedAbout("by the names on their packages"); !strings.Contains(asked, "144 kcal, 15 g protein") {
		t.Error("Gemini does not know the other values")
	}

	mystery := k.addProduct(t, product("Mystery", "have"))
	k.remote.gemini.when("by the names on their packages", fmt.Sprintf(`{"products":[{"id":%d,"info":"?","fiber_100g":-1}]}`, mystery.ID))
	for range 2 {
		if err := k.app.Explain(t.Context()); err != nil {
			t.Fatal(err)
		}
		k.remote.gemini.set("", down(500)) // nobody asks twice
	}
	if got := fiber(k.known(t, "Mystery").ProductDraft); got != "unknown" {
		t.Errorf("fiber that Gemini does not know = %s", got)
	}
}

// Somebody who does not know the fiber of a croissant must not read that the day had none.
func TestUnknownFiberIsNotNone(t *testing.T) {
	k := start(t)
	noodles, eggs := measured("Ramen noodles", "g", 500, 0), measured("Eggs", "pcs", 6, 0)
	noodles["kcal_100g"], noodles["fiber_100g"], noodles["fiber_source"], eggs["kcal_100g"] = 350, 3, "label", 150
	k.addProduct(t, noodles)
	k.addProduct(t, eggs)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)) // 200 g of noodles, and 180 kcal of eggs
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 100}})
	values := map[string]any{"kcal": 230, "protein": 5, "fat": 12, "carbs": 26}
	k.log(t, map[string]any{"name": "Croissant", "macros": values})
	values["fiber"] = 2
	k.log(t, map[string]any{"name": "Bread", "macros": values, "source": "estimate", "confidence": 60, "percent": 50})
	k.log(t, map[string]any{"name": "Crackers", "per_100g": values, "amount": 200, "unit": "g", "source": "manual"})
	if got, want := k.eatenFiber(t), "6 (0 estimated, 180 kcal unknown); 0 (0 estimated, 230 kcal unknown); 1 (1 estimated, 0 kcal unknown); 4 (0 estimated, 0 kcal unknown)"; got != want {
		t.Errorf("diary = %s, want %s", got, want)
	}
	total := call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from="+today+"&to="+today, nil)[0]
	if got, want := describeFiber(total.Macros), "11 (1 estimated, 410 kcal unknown)"; got != want {
		t.Errorf("day = %s, want %s", got, want)
	}

	entries := k.entries(t)
	k.correct(t, entries[1].ID, map[string]any{"macros": map[string]any{"kcal": 460, "protein": 5, "fat": 12, "carbs": 26}})
	k.correct(t, entries[2].ID, map[string]any{"macros": map[string]any{"kcal": 115, "protein": 5, "fat": 6, "carbs": 13, "fiber": 7}})
	k.correct(t, entries[0].ID, map[string]any{"parts": []map[string]any{{"id": partID(t, entries[0], "Eggs"), "grams": 0}}})
	if got, want := k.eatenFiber(t), "6 (0 estimated, 0 kcal unknown); 0 (0 estimated, 460 kcal unknown); 7 (0 estimated, 0 kcal unknown); 4 (0 estimated, 0 kcal unknown)"; got != want {
		t.Errorf("corrected diary = %s, want %s", got, want)
	}
	var raw []map[string]json.RawMessage
	_, body := k.send(t, http.MethodGet, "/api/macros/diary?date="+today, nil)
	if err := json.Unmarshal(body, &raw); err != nil || string(raw[1]["fiber_unknown_kcal"]) != "460" {
		t.Errorf("the screen does not hear what is unknown: %s", body)
	}
}
