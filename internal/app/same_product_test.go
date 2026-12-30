package app_test

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// matching makes Gemini say that everything that was bought is this product.
func (k kitchen) matching(name string) { k.remote.gemini.pick("The purchase: ", name) }

func (k kitchen) tick(t *testing.T, name string) {
	t.Helper()
	call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": name})
	k.buy(t, name)
}

func TestAddingAProductTwiceKeepsOneEntry(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Milk", "out")) // 144 kcal, typed
	again := map[string]any{"name": " milk", "category": "other", "stock_status": "have", "default_unit": "g", "kcal_100g": 0, "protein_100g": 0, "fat_100g": 0, "carbs_100g": 0}
	k.addProduct(t, again)
	if got := k.stocked(t); got != "Milk 144 manual 100 have" {
		t.Errorf("only the name again = %q", got)
	}
	again["kcal_100g"] = 64
	k.addProduct(t, again)
	if got := k.stocked(t); got != "Milk 64 manual 100 have" {
		t.Errorf("typed again = %q", got)
	}
	again["protein_100g"], again["fat_100g"] = 90, 90
	if code, _ := k.send(t, http.MethodPost, "/api/fridge/products", again); code != 422 {
		t.Errorf("impossible values = %d, want 422", code)
	}

	var people sync.WaitGroup
	for range 4 {
		people.Go(func() { k.send(t, http.MethodPost, "/api/fridge/products", product("Butter", "have")) })
	}
	people.Wait()
	if got := k.stock(t); got != "Butter have, Milk have" {
		t.Errorf("four people at the same time = %q", got)
	}
}

func TestScanningTheSamePackageAgain(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(oatLabel, nil) // no barcode, "Hafer Barista"
	first := scan(t, k, "")
	if first.ProductID != 0 {
		t.Fatalf("first scan = %+v, want something new", first)
	}
	body := product("Hafer Barista", "low")
	body["source"], body["confidence"] = "label", 90
	oat := k.addProduct(t, body)
	if again := scan(t, k, ""); again.ProductID != oat.ID || again.Draft.StockStatus != "have" || again.Draft.Kcal != 59 {
		t.Errorf("second scan = %+v, want the same product with the better values", again)
	}

	// Under another name, Gemini recognises it.
	k.remote.gemini.set(strings.Replace(oatLabel, "Hafer Barista", "Oat Drink Barista (Oatly)", 1), nil)
	k.matching(oat.Name)
	if again := scan(t, k, ""); again.ProductID != oat.ID || again.Draft.Name != "Hafer Barista" {
		t.Errorf("another name = %+v, want the same product with its own name", again)
	}
	// A new barcode for something that was only known by name.
	if again := scan(t, k, misoCode); again.ProductID != oat.ID || again.Draft.Barcode != misoCode {
		t.Errorf("first barcode = %+v, want it added to the product", again)
	}
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", oat.ID), withBarcode(body, unknownCode))
	if other := scan(t, k, misoCode); other.ProductID != 0 {
		t.Errorf("another barcode = %+v, want another product", other)
	}
}

func withBarcode(body map[string]any, digits string) map[string]any {
	body["barcode"] = digits
	return body
}

func TestTickingOffSomethingTheFridgeKnowsUnderAnotherName(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, product("Bio-Eier (Alnatura)", "out"))
	k.remote.gemini.set("", nil)
	k.matching(eggs.Name)
	k.tick(t, "Eggs")
	if got := k.stock(t); got != "Bio-Eier (Alnatura) have" {
		t.Errorf("fridge = %q, want the eggs that it knows", got)
	}

	k.remote.gemini.set("", down(503)) // from now on the name is known, also without Gemini
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", eggs.ID), map[string]any{"stock_status": "out"})
	call[any](t, k, http.MethodPost, "/api/shopping/clear-bought", nil)
	k.tick(t, "eggs")
	if got := k.stock(t); got != "Bio-Eier (Alnatura) have" || k.remote.gemini.questions() != 0 {
		t.Errorf("fridge = %q after %d questions, want the learned name", got, k.remote.gemini.questions())
	}
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	if id := recipe.Ingredients[1].ProductID; id == nil || *id != eggs.ID {
		t.Errorf("a new recipe does not know the eggs: %+v", recipe.Ingredients[1])
	}

	k.tick(t, "Foil") // unknown, and Gemini is down: better a new entry than none
	if got := k.stock(t); got != "Bio-Eier (Alnatura) have, Foil have" {
		t.Errorf("fridge = %q", got)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", eggs.ID), nil)
	k.tick(t, "Eggs")
	if got := k.stock(t); got != "Eggs have, Foil have" {
		t.Errorf("after deleting the eggs = %q", got)
	}
}

func TestBoughtAgainEveryWeek(t *testing.T) {
	k := start(t)
	milk := k.addProduct(t, product("Frische Vollmilch (Weihenstephan)", "low"))
	k.remote.gemini.when("Classify a message", shoppingIntent)
	// Gemini gets carried away and also wants to buy it.
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[],"restock":[{"id":%d,"quantity":""}],"bought_extra":[],"stock":[],"add":[
		{"name":"Frische Vollmilch (Weihenstephan)","quantity":"","category":"dairy"}]}`, milk.ID))
	k.runJobs(t)
	for week := 1; week <= 3; week++ {
		k.remote.telegram.receive(partnerA, "I bought milk")
		eventually(t, "the answer", func() bool {
			return strings.Count(k.remote.telegram.messages(), "✅ Bought: Frische Vollmilch (Weihenstephan)") == week
		})
	}
	if got := k.stock(t); got != "Frische Vollmilch (Weihenstephan) have" {
		t.Errorf("fridge = %q", got)
	}
	if got := k.needs(t); got != "" {
		t.Errorf("shopping list = %q, but it was just bought", got)
	}
}

func TestFactsReplaceAnEstimateOfTheSameProduct(t *testing.T) {
	k := start(t)
	guess := product("Tofu", "out")
	guess["source"], guess["confidence"], guess["kcal_100g"] = "estimate", 70, 120
	k.addProduct(t, guess)
	facts := product("tofu", "have")
	facts["source"] = "off" // without a rating, which the server adds
	if got := k.addProduct(t, facts); got.Kcal != 144 || got.Source != "off" || sure(got.Origin) != 85 {
		t.Errorf("tofu = %+v, want the facts", got)
	}
}

func TestTypingALearnedNameMakesNoSecondEntry(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, product("Bio-Eier (Alnatura)", "out"))
	k.matching(eggs.Name)
	k.tick(t, "Eggs")
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", eggs.ID), map[string]any{"stock_status": "out"})
	if got := k.addProduct(t, product("eggs", "have")); got.ID != eggs.ID || got.Name != "Bio-Eier (Alnatura)" || got.StockStatus != "have" {
		t.Errorf("typed again = %+v, want the eggs that the fridge knows", got)
	}
}

func TestAnotherBarcodeIsAnotherProduct(t *testing.T) {
	k := start(t)
	k.addProduct(t, withBarcode(product("Misopaste (Arche)", "have"), unknownCode)) // the name that Open Food Facts has for misoCode
	if seen := scan(t, k, misoCode); seen.ProductID != 0 || seen.Draft.Barcode != misoCode {
		t.Errorf("scan = %+v, want something new", seen)
	}
	k.runJobs(t)
	k.photograph(t, "/fridge", "", misoCode)
	k.waitForMessage(t, "In the fridge now")
	k.addProduct(t, withBarcode(product("misopaste (arche)", "have"), mysteryCode)) // typed
	if got := k.stock(t); strings.Count(strings.ToLower(got), "misopaste (arche) have") != 3 {
		t.Errorf("fridge = %q, want three products", got)
	}
	if code, body := k.send(t, http.MethodPost, "/api/fridge/products", withBarcode(product("Butter", "have"), misoCode)); code != 409 {
		t.Errorf("a wrong digit = %d %s, want 409 instead of changed miso", code, body)
	}
}

func TestAScannedNameIsLearnedWhenItIsSaved(t *testing.T) {
	k := start(t)
	name := k.upload(t)
	body := product("Hafer Barista", "low")
	body["image"] = name
	oat := k.addProduct(t, body)
	recipe := maps.Clone(ramen)
	recipe["ingredients"] = []map[string]any{{"name": "Oat Drink Barista (Oatly)", "amount": 200, "unit": "ml", "store_category": "dairy"}}
	waiting := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", recipe)
	k.remote.gemini.set(strings.Replace(oatLabel, "Hafer Barista", "Oat Drink Barista (Oatly)", 1), nil)
	k.matching(oat.Name)

	seen := scan(t, k, "")
	if seen.ProductID != oat.ID || seen.PackageName != "Oat Drink Barista (Oatly)" {
		t.Fatalf("scan = %+v, want the name on the package", seen)
	}
	body["package_name"] = seen.PackageName
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", oat.ID), body)
	if id := k.saved(t, waiting.ID).Ingredients[0].ProductID; id == nil || *id != oat.ID {
		t.Error("the recipe still waits for a product with this name")
	}
	asked := k.remote.gemini.questions()
	if again := scan(t, k, ""); again.ProductID != oat.ID || k.remote.gemini.questions() != asked+1 {
		t.Errorf("scanned again = %+v after %d questions, want only the one about the label", again, k.remote.gemini.questions()-asked)
	}

	// The picture of Open Food Facts is not needed, because the product has one.
	if known := scan(t, k, misoCode); known.ProductID != oat.ID || known.Draft.Image != name {
		t.Errorf("with a barcode = %+v", known)
	}
	if files, _ := os.ReadDir(filepath.Join(k.dir, "uploads")); len(files) != 1 {
		t.Errorf("%d pictures, want 1", len(files))
	}
}

// Another model decides then. A product that is there twice is easier to notice than smoked tofu that became plain tofu.
func TestMatchingWithoutTheDecisionModel(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(oatLabel, map[string]int{"decide": 503})
	milk := k.addProduct(t, product("Milk", "out"))
	for sure, want := range map[string]int64{"certain": milk.ID, "likely": 0, "guess": 0} {
		k.remote.gemini.when("The purchase: ", fmt.Sprintf(`{"purchase0":{"option":"product0","sure":%q}}`, sure))
		if got := scan(t, k, "").ProductID; got != want {
			t.Errorf("%s: product %d, want %d", sure, got, want)
		}
	}
}
