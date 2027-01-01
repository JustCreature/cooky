package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// levels lists the fridge as "Name level, quantity".
func (k kitchen) levels(t *testing.T) string {
	t.Helper()
	var out []string
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		out = append(out, p.Name+" "+p.Level())
	}
	return strings.Join(out, "; ")
}

func (k kitchen) expectLevels(t *testing.T, when, want string) {
	t.Helper()
	if got := k.levels(t); got != want {
		t.Errorf("%s: fridge = %q, want %q", when, got, want)
	}
}

// measured is a product with a quantity, and with the size of its package unless that is 0.
func measured(name, unit string, quantity, size float64) map[string]any {
	p := product(name, "have")
	p["default_unit"], p["quantity"] = unit, quantity
	if size > 0 {
		p["package_quantity"] = size
	}
	if unit == "pcs" {
		p["grams_per_piece"] = 60
	}
	return p
}

func TestCookingTakesWhatWasUsedOutOfTheFridge(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, measured("Eggs", "pcs", 6, 10))
	k.addProduct(t, measured("Spaghetti", "g", 300, 500))
	bacon := k.addProduct(t, product("Bacon", "have")) // nobody knows how much
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", carbonara)

	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": bacon.ID, "amount": 100})
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned"})
	k.expectLevels(t, "nothing was cooked", "Bacon have; Eggs have, 6 pcs; Spaghetti have, 300 g")

	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": bacon.ID, "amount": 100})
	for _, u := range k.active(t).Session.Used {
		if u.Name == "Eggs" { // four instead of three
			call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", u.ID), map[string]any{"grams": 240})
		}
	}
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	k.expectLevels(t, "after cooking", "Bacon have; Eggs low, 2 pcs; Spaghetti low, 50 g")

	k.cook(t, recipe) // it needs more than there is
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	k.expectLevels(t, "after cooking again", "Bacon have; Eggs out; Spaghetti out")
	if got := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[1]; got.ID != eggs.ID || got.Quantity == nil || *got.Quantity != 0 {
		t.Errorf("eggs = %+v, want 0", got)
	}
}

func TestChangingTheQuantityByHand(t *testing.T) {
	k := start(t)
	flour := k.addProduct(t, measured("Flour", "g", 1000, 1000))
	stock := func(body map[string]any) int {
		code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", flour.ID), body)
		return code
	}
	stock(map[string]any{"quantity": 350})
	k.expectLevels(t, "measured", "Flour have, 350 g")
	stock(map[string]any{"stock_status": "low"})
	k.expectLevels(t, "a level keeps the quantity", "Flour low, 350 g")
	stock(map[string]any{"stock_status": "out"})
	k.expectLevels(t, "out", "Flour out")
	stock(map[string]any{"stock_status": "have"})
	k.expectLevels(t, "there is some after all", "Flour have")
	for name, body := range map[string]map[string]any{"nothing": {}, "less than nothing": {"quantity": -1}} {
		if code := stock(body); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	form := measured("Flour", "g", 0, 1000)
	path := fmt.Sprintf("/api/fridge/products/%d", flour.ID)
	call[any](t, k, http.MethodPut, path, form)
	k.expectLevels(t, "form with 0", "Flour out")
	form["quantity"], form["stock_status"] = 200, "out"
	call[any](t, k, http.MethodPut, path, form)
	k.expectLevels(t, "form with a new quantity", "Flour have, 200 g")
	call[any](t, k, http.MethodPut, path, form)
	k.expectLevels(t, "form with only the level", "Flour out")
}

func TestBuyingAddsToTheQuantity(t *testing.T) {
	k := start(t)
	k.addProduct(t, measured("Flour", "g", 100, 1000))
	k.addProduct(t, measured("Milk", "ml", 200, 0)) // the size of the package is not known
	buy := func(name, quantity string) {
		t.Helper()
		call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": name, "quantity": quantity})
		k.buy(t, name)
	}
	buy("Flour", "")
	k.expectLevels(t, "one package", "Flour have, 1.1 kg; Milk have, 200 ml")
	buy("Flour", "500 g")
	buy("Milk", "2 l")
	k.expectLevels(t, "what the list says", "Flour have, 1.6 kg; Milk have, 2.2 l")
	for _, i := range k.shopping(t) {
		if i.Name == "Milk" { // not in the store after all
			call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/shopping/%d", i.ID), map[string]any{"is_bought": false})
		}
	}
	k.expectLevels(t, "put back", "Flour have, 1.6 kg; Milk have, 200 ml")
	k.buy(t, "Milk")
	buy("Milk", "")
	k.expectLevels(t, "nobody knows how much", "Flour have, 1.6 kg; Milk have")
	buy("Juice", "1,5 l")
	k.expectLevels(t, "a new product", "Flour have, 1.6 kg; Juice have, 1.5 l; Milk have")

	again := measured("flour", "g", 400, 0)
	k.addProduct(t, again)
	k.expectLevels(t, "added again by hand", "Flour have, 2 kg; Juice have, 1.5 l; Milk have")
}

func TestRecipesBuyWholePackages(t *testing.T) {
	k := start(t)
	k.addProduct(t, measured("Eggs", "pcs", 1, 10))
	k.addProduct(t, measured("Spaghetti", "g", 0, 0))
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", carbonara)
	k.plan(t, recipe, true)
	if got := k.needs(t); got != "Eggs 2 pcs (Carbonara), Spaghetti 250 g (Carbonara)" { // one egg is there
		t.Errorf("list = %q", got)
	}
	atHome := func() bool {
		return call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)[0].FromFridge
	}
	if atHome() {
		t.Error("the recipe is said to be at home")
	}
	k.buy(t, "Eggs")
	k.buy(t, "Spaghetti") // the package is larger than what the recipe needs, but nobody knows how large
	k.expectLevels(t, "bought", "Eggs have, 11 pcs; Spaghetti have")
	if !atHome() {
		t.Error("the recipe is not at home after shopping")
	}
	k.addProduct(t, measured("Spaghetti", "g", 249, 0))
	if atHome() || k.levels(t) != "Eggs have, 11 pcs; Spaghetti have, 249 g" {
		t.Errorf("249 g are said to be enough for 250 g: %s", k.levels(t))
	}
}

func TestAPhotoReplacesWhatTheCheckMarkCounted(t *testing.T) {
	k := start(t)
	k.addProduct(t, measured("Milk", "ml", 500, 1000))
	list := k.need(t, "Milk")
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[%d],"restock":[],"bought_extra":[],"add":[],"stock":[]}`, list["Milk"]))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "I bought everything")
	k.waitForMessage(t, "Bought: Milk")
	k.expectLevels(t, "one package", "Milk have, 1.5 l")

	twice := func(packages int) string {
		return strings.Replace(on(milk, "0", -1), `"number"`, fmt.Sprintf(`"size":"1 l","packages":%d,"number"`, packages), 1)
	}
	k.remote.gemini.pick("The purchase: Frische Vollmilch", "Milk")
	k.remote.gemini.when(groceriesOf, `{"products":[`+twice(2)+`,`+twice(1)+`]}`) // the same milk from two sides
	k.photograph(t, "", "", "", "")
	k.waitForMessage(t, "• Milk (2.5 l): ")
	k.expectLevels(t, "the photos show two", "Milk have, 2.5 l")

	k.clock.Advance(time.Hour)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "• Milk (4.5 l): ")
}

func TestPhotosThatFailAreNotCountedTwice(t *testing.T) {
	k := start(t)
	miso := measured("Miso", "g", 100, 300)
	miso["barcode"] = misoCode
	k.addProduct(t, miso)
	k.remote.gemini.set("", down(500))
	k.runJobs(t)
	k.photograph(t, "/fridge", "", misoCode, "") // the barcode is known, but Gemini has to look at the second one
	k.waitForMessage(t, "Send /fridge to try these photos again")
	k.expectLevels(t, "after the failure", "Miso have, 100 g")
	k.remote.gemini.set("", nil)
	k.remote.gemini.when(groceriesOf, `{"products":[]}`)
	k.remote.telegram.receive(partnerA, "/fridge")
	k.waitForMessage(t, "• Miso (400 g)")
}

func TestScanningAddsAPackage(t *testing.T) {
	k := start(t)
	scan := func() domain.ScanResult {
		return call[domain.ScanResult](t, k, http.MethodPost, "/api/fridge/scan", map[string]any{"photo": photo(t, misoCode)})
	}
	seen := scan()
	if seen.Draft.Package == nil || *seen.Draft.Package != 300 || seen.Draft.Quantity == nil || *seen.Draft.Quantity != 300 {
		t.Fatalf("new product = %+v, want one package of 300 g", seen.Draft)
	}
	k.addProduct(t, map[string]any{
		"name": seen.Draft.Name, "barcode": seen.Draft.Barcode, "category": "pantry", "stock_status": "have", "default_unit": "g",
		"kcal_100g": 198, "protein_100g": 12, "fat_100g": 6, "carbs_100g": 26, "source": "off", "quantity": 300, "package_quantity": 300,
	})
	if again := scan(); again.ProductID == 0 || *again.Draft.Quantity != 600 {
		t.Errorf("scanned again = %+v, want 600 g to confirm", again.Draft)
	}
	k.need(t, seen.Draft.Name)
	k.buy(t, seen.Draft.Name) // and then scanned at home
	if again := scan(); *again.Draft.Quantity != 600 {
		t.Errorf("scanned after the check mark = %v g, want 600", *again.Draft.Quantity)
	}
}

func TestQuantitiesInMessages(t *testing.T) {
	k := start(t)
	milk, rice := k.addProduct(t, measured("Milk", "ml", 200, 1000)), k.addProduct(t, product("Rice", "have"))
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[],"restock":[{"id":%d,"quantity":"2 l"}],
		"bought_extra":[{"name":"Butter","quantity":"250 g","category":"dairy"}],"add":[],"stock":[{"id":%d,"level":"low","quantity":"300 g"}]}`, milk.ID, rice.ID))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "bought 2 l of milk and 250 g butter, only 300 g rice left")
	k.waitForMessage(t, "Rice: low, 300 g")
	k.expectLevels(t, "after the message", "Butter have, 250 g; Milk have, 2.2 l; Rice low, 300 g")
	if asked := k.remote.gemini.askedAbout("Update a household"); !strings.Contains(asked, `\"info\":\"have, 200 ml\"`) {
		t.Error("Gemini does not know how much there is")
	}
}

func TestAScanCountsOnlyWhenItIsSaved(t *testing.T) {
	k := start(t)
	miso := measured("Miso", "g", 100, 300)
	miso["barcode"] = misoCode
	known := k.addProduct(t, miso)
	k.need(t, "Miso")
	k.buy(t, "Miso")
	k.expectLevels(t, "checked off", "Miso have, 400 g")
	check := func(bought bool) {
		t.Helper()
		call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/shopping/%d", k.shopping(t)[0].ID), map[string]any{"is_bought": bought})
	}

	seen := call[domain.ScanResult](t, k, http.MethodPost, "/api/fridge/barcode", map[string]any{"barcode": misoCode})
	if seen.ProductID != known.ID || seen.Draft.Quantity == nil || *seen.Draft.Quantity != 400 {
		t.Errorf("looked up = %+v, want the 400 g that are there", seen)
	}
	for range 2 { // the first form is closed without saving
		if seen = scan(t, k, misoCode); *seen.Draft.Quantity != 400 {
			t.Fatalf("scanned = %v g, want 400: the package is already counted", *seen.Draft.Quantity)
		}
	}
	check(false)
	k.expectLevels(t, "put back after a scan that nobody saved", "Miso have, 100 g")
	check(true)

	miso["quantity"], miso["scanned"] = 700, true // two packages, corrected in the form
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", known.ID), miso)
	if seen = scan(t, k, misoCode); *seen.Draft.Quantity != 1000 {
		t.Errorf("the next package = %v g, want 1000", *seen.Draft.Quantity)
	}
	check(false)
	k.expectLevels(t, "put back after the scan was saved", "Miso have, 700 g")
}

func TestPhotosWithABlurredBarcodeKeepTheirQuantity(t *testing.T) {
	k := start(t)
	k.addProduct(t, func() map[string]any {
		p := measured("Hafer Barista", "ml", 0, 0)
		p["barcode"] = "4008400401621"
		return p
	}())
	seen := func(barcode, size string) string {
		return strings.NewReplacer(`"barcode":""`, `"barcode":"`+barcode+`","size":"`+size+`","packages":2`).Replace(on(milk, "0", -1))
	}
	k.remote.gemini.when(groceriesOf, `{"products":[`+seen(misoCode, "300 g")+`,`+seen("4008400401621", "1 l")+`]}`)
	k.runJobs(t)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "Hafer Barista (2 l)")
	k.expectLevels(t, "two packages of both", "Hafer Barista have, 2 l; Misopaste (Arche) have, 600 g")
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		if p.Package == nil || p.Name == "Hafer Barista" && *p.Package != 1000 {
			t.Errorf("package of %s = %v", p.Name, p.Package)
		}
	}
}

func TestTheSamePackageInAnotherUnitCountsOnce(t *testing.T) {
	k := start(t)
	eggs := measured("Eggs", "g", 0, 600)
	k.addProduct(t, eggs)
	seen := func(unit string, quantity int) string {
		return strings.NewReplacer("Frische Vollmilch (Weihenstephan)", "Eggs", `"default_unit":"ml"`, `"default_unit":"`+unit+`"`, `"grams_per_piece":0`, `"grams_per_piece":60`,
			`"number"`, fmt.Sprintf(`"loose":"%d %s","number"`, quantity, unit)).Replace(on(milk, "0", -1))
	}
	k.remote.gemini.when(groceriesOf, `{"products":[`+seen("g", 600)+`,`+seen("pcs", 10)+`]}`)
	k.runJobs(t)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "Eggs (600 g)")
	k.expectLevels(t, "seen from two sides", "Eggs have, 600 g")
}

func TestTheAnswerSaysWhatTheFridgeSays(t *testing.T) {
	k := start(t)
	rice, flour, oats := k.addProduct(t, measured("Rice", "g", 500, 0)), k.addProduct(t, measured("Flour", "g", 500, 0)), k.addProduct(t, measured("Oats", "g", 500, 0))
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[],"restock":[],"add":[],
		"bought_extra":[{"name":"Butter","quantity":"0 g","category":"dairy"},{"name":"Salt","quantity":"5000 kg","category":"pantry"}],
		"stock":[{"id":%d,"level":"low","quantity":""},{"id":%d,"level":"have","quantity":"0 g"},
			{"id":%d,"level":"low","quantity":""},{"id":%d,"level":"low","quantity":"200 g"}]}`, rice.ID, flour.ID, oats.ID, oats.ID))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "little rice left, no flour, 200 g oats, and I bought butter and salt")
	k.waitForMessage(t, "Fridge: Flour: out, Oats: low, 200 g, Rice: low, 500 g")
	k.expectLevels(t, "after the message", "Butter have; Flour out; Oats low, 200 g; Rice low, 500 g; Salt have")
}

func TestAddingAgainWithAnExactRest(t *testing.T) {
	k := start(t)
	k.addProduct(t, measured("Rice", "g", 500, 0))
	k.addProduct(t, measured("Flour", "g", 0, 1000))
	for _, name := range []string{"Rice", "Flour"} {
		again := measured(name, "g", 150, 0)
		again["stock_status"] = "low"
		k.addProduct(t, again)
	}
	k.expectLevels(t, "150 g are left of both", "Flour low, 150 g; Rice low, 150 g")
	none := measured("Rice", "g", 0, 0)
	none["stock_status"] = "low"
	k.addProduct(t, none)
	k.expectLevels(t, "nothing is left", "Flour low, 150 g; Rice out")
}

func TestPeopleKeepCountingInPackages(t *testing.T) {
	k := start(t)
	draft := measured("Milk", "ml", 1200, 1000)
	draft["in_packages"] = true
	milk := k.addProduct(t, draft)
	path := fmt.Sprintf("/api/fridge/products/%d", milk.ID)
	counted := func(when string, want bool) {
		t.Helper()
		if now := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil); len(now) != 1 || now[0].InPackages != want {
			t.Errorf("%s: %+v, want in_packages %v", when, now, want)
		}
	}
	counted("saved", true)
	call[any](t, k, http.MethodPatch, path+"/stock", map[string]any{"quantity": 2000})
	counted("another quantity", true)
	call[any](t, k, http.MethodPatch, path, map[string]any{"kcal_100g": 47})
	counted("a correction of the assistant", true)
	k.addProduct(t, measured("Milk", "ml", 1000, 1000))
	counted("bought again", true)
	k.expectLevels(t, "bought again", "Milk have, 3 l")
	form := measured("Milk", "ml", 3000, 1000)
	call[any](t, k, http.MethodPut, path, form)
	counted("somebody has chosen ml", false)
	k.addProduct(t, draft)
	counted("added again, in packages", true)
	form["in_packages"] = true
	delete(form, "package_quantity")
	call[any](t, k, http.MethodPut, path, form)
	counted("without the size of a package", false)
}
