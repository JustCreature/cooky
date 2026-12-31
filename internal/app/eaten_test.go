package app_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// entries returns today's diary.
func (k kitchen) entries(t *testing.T) []domain.MacroEntry {
	t.Helper()
	return call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil)
}

func (k kitchen) correct(t *testing.T, id int64, change map[string]any) {
	t.Helper()
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", id), change)
}

func TestWhatSomebodyEatsLeavesTheFridge(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 500, 400))
	eggs := k.addProduct(t, measured("Eggs", "pcs", 6, 10))
	bread := k.addProduct(t, product("Bread", "have")) // nobody knows how much
	eat := func(product domain.Product, amount float64, unit string) int64 {
		t.Helper()
		k.log(t, map[string]any{"product_id": product.ID, "amount": amount, "unit": unit})
		list := k.entries(t)
		return list[len(list)-1].ID
	}
	remove := func(id int64) {
		t.Helper()
		call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/macros/diary/%d", id), nil)
	}

	eat(cheese, 100, "g")
	slice := eat(bread, 50, "g")
	eat(eggs, 120, "g")                                                                                                     // two of them
	k.log(t, map[string]any{"name": "Cheese", "macros": map[string]any{"kcal": 300, "protein": 20, "fat": 25, "carbs": 0}}) // in a restaurant
	k.expectLevels(t, "eaten", "Bread have; Cheese have, 400 g; Eggs have, 4 pcs")

	more := eat(cheese, 320, "g")
	k.expectLevels(t, "not much is left", "Bread have; Cheese low, 80 g; Eggs have, 4 pcs")
	last := eat(cheese, 200, "g") // more than the fridge knew about
	k.expectLevels(t, "nothing is left", "Bread have; Cheese out; Eggs have, 4 pcs")

	remove(last)
	k.expectLevels(t, "only what was there comes back", "Bread have; Cheese low, 80 g; Eggs have, 4 pcs")
	remove(more)
	remove(slice)
	k.expectLevels(t, "none of it was eaten", "Bread have; Cheese have, 400 g; Eggs have, 4 pcs")

	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", eggs.ID), nil)
	for _, e := range k.entries(t) {
		remove(e.ID) // also what is no longer in the fridge
	}
	k.expectLevels(t, "an empty diary", "Bread have; Cheese have, 500 g")
}

func TestAnotherPortionOfWhatTheFridgeDidNotHave(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 80, 400))
	ham := k.addProduct(t, measured("Ham", "g", 100, 400))
	bread := k.addProduct(t, product("Bread", "have")) // nobody knows how much
	eat := func(product domain.Product, grams float64) int64 {
		t.Helper()
		k.log(t, map[string]any{"product_id": product.ID, "amount": grams})
		list := k.entries(t)
		return list[len(list)-1].ID
	}

	much := eat(cheese, 200) // 80 of them were there
	k.correct(t, much, map[string]any{"times": 0.5})
	k.expectLevels(t, "100 g are still more than there was", "Bread have; Cheese out; Ham have, 100 g")
	k.correct(t, much, map[string]any{"times": 0.5})
	k.expectLevels(t, "50 of the 80 g", "Bread have; Cheese low, 30 g; Ham have, 100 g")

	slices := eat(ham, 80)
	k.correct(t, slices, map[string]any{"times": 2})
	k.expectLevels(t, "more than there was", "Bread have; Cheese low, 30 g; Ham out")
	k.correct(t, slices, map[string]any{"times": 0.5})
	k.expectLevels(t, "the first portion again", "Bread have; Cheese low, 30 g; Ham low, 20 g")

	// "I ate 50 g of the bread, 300 g are left. No, it was 75 g." Then 300 g are still left.
	slice := eat(bread, 50)
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", bread.ID), map[string]any{"quantity": 300})
	k.correct(t, slice, map[string]any{"times": 1.5})
	k.expectLevels(t, "counted after the meal", "Bread have, 300 g; Cheese low, 30 g; Ham low, 20 g")
	k.correct(t, slice, map[string]any{"times": 0.5})
	k.expectLevels(t, "none of it came from what was counted", "Bread have, 300 g; Cheese low, 30 g; Ham low, 20 g")
}

func TestTwoPeopleShareSomethingFromTheFridge(t *testing.T) {
	k := start(t)
	pizza := k.addProduct(t, measured("Pizza", "g", 400, 400))
	for person, percent := range map[string]float64{"person1": 62.5, "person2": 37.5} {
		k.log(t, map[string]any{"product_id": pizza.ID, "amount": 400, "percent": percent, "person": person})
	}
	k.expectLevels(t, "eaten once", "Pizza out")
	for _, e := range k.entries(t) {
		if want := map[string]string{"person1": "250 g 360", "person2": "150 g 216"}[e.Person]; fmt.Sprintf("%s %.0f", e.Amount, e.Kcal) != want {
			t.Errorf("%s = %s %.0f, want %s", e.Person, e.Amount, e.Kcal, want)
		}
	}
}

func TestTheAppDividesASharedDish(t *testing.T) {
	k := start(t)
	doner := map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 800, "protein": 45, "fat": 40, "carbs": 65}, "source": "estimate", "confidence": 70}
	doner["date"], doner["meal"] = today, "lunch"
	for person, percent := range map[string]float64{"person1": 70, "person2": 30} {
		doner["person"], doner["percent"] = person, percent
		stored := call[domain.MacroEntry](t, k, http.MethodPost, "/api/macros/diary", doner) // the assistant answers with these numbers
		if stored.ID == 0 || math.Round(stored.Kcal) != 8*percent || stored.Person != person {
			t.Errorf("stored = %+v", stored)
		}
	}
	got := map[string]domain.MacroEntry{}
	for _, e := range k.entries(t) {
		got[e.Person] = e
	}
	if me, wife := got["person1"], got["person2"]; math.Round(me.Kcal) != 560 || math.Round(wife.Kcal) != 240 || me.Amount != "70%" || wife.Source != "estimate" || sure(wife.Origin) != 70 {
		t.Errorf("me = %+v, wife = %+v", me, wife)
	}
	k.correct(t, got["person1"].ID, map[string]any{"times": 0.5})
	if e := k.entries(t); e[0].Amount != "35%" && e[1].Amount != "35%" {
		t.Errorf("diary = %+v, want 35%%", e)
	}
}

func TestAnotherPortionKeepsTheSource(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 500, 0))
	half := map[string]any{"kcal": 500, "protein": 30, "fat": 20, "carbs": 50}
	k.log(t, map[string]any{"name": "Döner", "macros": half, "source": "estimate", "confidence": 70})
	k.log(t, map[string]any{"name": "Döner", "macros": half, "source": "estimate", "confidence": 70, "person": "person2"})
	k.log(t, map[string]any{"product_id": cheese.ID, "amount": 100})
	list := k.entries(t)
	mine, hers, slice := list[0].ID, list[1].ID, list[2].ID
	show := func() string {
		var out []string
		for _, e := range k.entries(t) {
			out = append(out, strings.Join(strings.Fields(fmt.Sprintf("%s %s %.0f %s %d", e.Person, e.Amount, e.Kcal, e.Source, sure(e.Origin))), " "))
		}
		return strings.Join(out, "; ")
	}

	k.correct(t, mine, map[string]any{"times": 1.4, "amount": "70%"}) // 70 to 30 instead of half and half
	k.correct(t, hers, map[string]any{"times": 0.6})
	k.correct(t, slice, map[string]any{"times": 1.5, "meal": "dinner"})
	if got := show(); got != "person1 70% 700 estimate 70; person2 300 estimate 70; person1 150 g 216 manual 100" {
		t.Errorf("diary = %s", got)
	}
	k.expectLevels(t, "one and a half slices", "Cheese have, 350 g")
	k.correct(t, slice, map[string]any{"times": 0.5})
	k.expectLevels(t, "a smaller slice", "Cheese have, 425 g")

	k.correct(t, mine, map[string]any{"macros": map[string]any{"kcal": 800, "protein": 42, "fat": 28, "carbs": 70}}) // somebody knows better
	k.correct(t, hers, map[string]any{"amount": "1/3"})
	k.correct(t, hers, map[string]any{"times": 2})
	if got := show(); got != "person1 70% 800 manual 100; person2 1/3 × 2 600 estimate 70; person1 75 g 108 manual 100" {
		t.Errorf("diary = %s", got)
	}

	for name, change := range map[string]map[string]any{
		"both": {"times": 2, "macros": half}, "nothing left": {"times": 0}, "less than nothing": {"times": -1},
	} {
		if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", slice), change); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
}

// eatPackage logs 100 g of something with a barcode, a nutrition table with 400 kcal per 100 g, or both.
func (k kitchen) eatPackage(t *testing.T, name, barcode string, table bool, more map[string]any) (int, string) {
	t.Helper()
	body := map[string]any{"date": today, "person": "person1", "meal": "snack", "name": name, "amount": 100}
	if barcode != "" {
		body["barcode"] = barcode
	}
	if table {
		body["per_100g"], body["source"], body["confidence"] = map[string]any{"kcal": 400, "protein": 10, "fat": 10, "carbs": 60}, "label", 90
	}
	for key, value := range more {
		body[key] = value
	}
	code, answer := k.send(t, http.MethodPost, "/api/macros/diary", body)
	return code, string(answer)
}

func (k kitchen) known(t *testing.T, name string) domain.Product {
	t.Helper()
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("the fridge does not know %s", name)
	return domain.Product{}
}

func TestPackagesThatSomebodyAteAreInTheFridge(t *testing.T) {
	k := start(t)
	eat := func(name, barcode string, table bool, more map[string]any) {
		t.Helper()
		if code, answer := k.eatPackage(t, name, barcode, table, more); code != http.StatusCreated {
			t.Fatalf("%s = %d %s", name, code, answer)
		}
	}
	const unknown, half = "4006381333931", 50
	eat("Miso", misoCode, false, map[string]any{"percent": half})
	eat("Miso", misoCode, false, map[string]any{"percent": half, "person": "person2"})
	eat("Cookies", unknown, true, map[string]any{"category": "bakery"}) // nobody knows this barcode
	eat("Oat milk", mysteryCode, true, map[string]any{"unit": "ml"})    // Open Food Facts has only its name
	eat("Chips", "", true, nil)
	k.log(t, map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 700, "protein": 35, "fat": 30, "carbs": 70}, "source": "estimate", "confidence": 60})
	want := "person1 snack Miso 50 g 99\nperson2 snack Miso 50 g 99\nperson1 snack Cookies 100 g 400\nperson1 snack Oat milk 100 ml 400\nperson1 snack Chips 100 g 400\nperson1 lunch Döner  700"
	if got := k.diary(t); got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	k.expectLevels(t, "eaten, and not the döner", "Chips out; Cookies out; Miso have, 200 g; Oat milk out")
	miso, cookies, oats := k.known(t, "Miso"), k.known(t, "Cookies"), k.known(t, "Oat milk")
	if miso.Barcode != misoCode || miso.Source != "off" || miso.Kcal != 198 || miso.Package == nil || *miso.Package != 300 || miso.Image == "" {
		t.Errorf("miso = %+v, want everything from Open Food Facts", miso)
	}
	if cookies.Barcode != unknown || cookies.Source != "label" || sure(cookies.Origin) != 95 || cookies.Kcal != 400 || cookies.Category != "bakery" {
		t.Errorf("cookies = %+v, want the values of the table and the barcode", cookies)
	}
	if oats.Barcode != mysteryCode || oats.Source != "label" || oats.Category != "dairy" || oats.DefaultUnit != "ml" {
		t.Errorf("oat milk = %+v", oats)
	}

	// The next one is bought, and then eaten: that is subtracted.
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", miso.ID), map[string]any{"quantity": 300})
	eat("Miso soup paste", misoCode, false, nil)
	k.expectLevels(t, "as much as was eaten", "Chips out; Cookies out; Miso have, 200 g; Oat milk out")
	eat("Chips", "", true, nil) // the same name is the same product
	k.expectLevels(t, "eaten once more", "Chips out; Cookies out; Miso have, 200 g; Oat milk out")
}

func TestTheRestOfANewPackageStaysInTheFridge(t *testing.T) {
	k := start(t)
	half := func(more map[string]any) map[string]any {
		more["percent"] = 50
		return more
	}
	share := func(name string, more map[string]any) (left string) {
		t.Helper()
		for _, person := range []string{"person1", "person2"} {
			more["person"] = person
			code, answer := k.eatPackage(t, name, "", true, more)
			var entry domain.MacroEntry
			if err := json.Unmarshal([]byte(answer), &entry); code != http.StatusCreated || err != nil {
				t.Fatalf("%s = %d %s", name, code, answer)
			}
			left = entry.Left
		}
		return left
	}
	for name, eaten := range map[string]struct {
		body map[string]any
		left string
	}{
		"Milk":     {map[string]any{"amount": 330, "unit": "ml", "whole_package": 1000}, "have, 340 ml"},
		"Cookies":  {half(map[string]any{"amount": 150, "whole_package": 150}), "out"},
		"Crisps":   {half(map[string]any{"amount": 450, "whole_package": 300}), "have, 150 g"}, // from two bags
		"Crackers": {half(map[string]any{"amount": 90, "whole_package": 100}), "low, 10 g"},
		"Nuts":     {half(map[string]any{"amount": 90}), "out"}, // nobody knows
	} {
		if left := share(name, eaten.body); left != eaten.left {
			t.Errorf("%s: left = %q, want %q", name, left, eaten.left)
		}
	}
	k.expectLevels(t, "the rest", "Cookies out; Crackers low, 10 g; Crisps have, 150 g; Milk have, 340 ml; Nuts out")
	for _, e := range k.entries(t) {
		if e.Name == "Milk" && e.Person == "person2" {
			call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/macros/diary/%d", e.ID), nil)
		}
	}
	if milk := k.known(t, "Milk"); *milk.Quantity != 670 {
		t.Errorf("milk = %v, want what the other person did not drink after all", *milk.Quantity)
	}
}

// Ticked off without an amount, the milk was "have" and nothing more. What its package holds is known when somebody drinks from it.
func TestTheRestOfAPackageFromTheShoppingListStaysInTheFridge(t *testing.T) {
	k := start(t)
	k.need(t, "Milk", "Miso", "Rice")
	k.buy(t, "Milk")
	k.buy(t, "Miso")
	k.buy(t, "Rice")
	eat := func(name, barcode string, more map[string]any) {
		t.Helper()
		more["product_id"] = k.known(t, name).ID
		if code, answer := k.eatPackage(t, name, barcode, true, more); code != http.StatusCreated {
			t.Fatalf("%s = %d %s", name, code, answer)
		}
	}
	eat("Milk", "", map[string]any{"amount": 330, "unit": "ml", "whole_package": 1000})
	eat("Miso", misoCode, map[string]any{"percent": 50}) // 300 g, says Open Food Facts
	eat("Miso", misoCode, map[string]any{"percent": 50, "person": "person2"})
	eat("Rice", "", map[string]any{}) // still nobody knows
	k.expectLevels(t, "the rest", "Milk have, 670 ml; Miso have, 200 g; Rice have")
}

// The values of a barcode are only known when Open Food Facts has answered.
func TestAnImpossiblePortionOfAPackageLeavesNothing(t *testing.T) {
	k := start(t)
	k.need(t, "Paste")
	k.buy(t, "Paste")
	for name, more := range map[string]map[string]any{
		"a new package":              {},
		"one from the shopping list": {"product_id": k.known(t, "Paste").ID},
	} {
		more["amount"] = 9000 // of miso with 198 kcal per 100 g
		if code, answer := k.eatPackage(t, "Miso", misoCode, false, more); code != 422 || !strings.Contains(answer, "Check the amount") {
			t.Errorf("%s = %d %s, want 422", name, code, answer)
		}
		if files := k.files(); files != 0 {
			t.Errorf("%s: %d pictures are left", name, files)
		}
		k.expectLevels(t, name, "Paste have")
		if k.known(t, "Paste").HasNutrition() {
			t.Errorf("%s: a refused request has changed the product", name)
		}
	}
}

func TestARefusedPackageLeavesNoPicture(t *testing.T) {
	k := start(t)
	picture := k.upload(t)
	impossible := map[string]any{"kcal": 100, "protein": 60, "fat": 60, "carbs": 60}
	code, answer := k.eatPackage(t, "Oat milk", pictureCode, false, map[string]any{"image": picture, "per_100g": impossible, "source": "label", "confidence": 90})
	if code != 422 {
		t.Fatalf("impossible values = %d %s, want 422", code, answer)
	}
	if n := k.files(); n != 1 {
		t.Errorf("%d pictures, want only the uploaded one, for the next try", n)
	}
	if code, answer := k.eatPackage(t, "Oat milk", pictureCode, true, map[string]any{"image": picture}); code != http.StatusCreated {
		t.Fatalf("the next try = %d %s", code, answer)
	}
	if p := k.known(t, "Oat milk"); k.files() != 2 || p.Photos != 2 || p.Image == picture || p.Image == "" {
		t.Errorf("%d pictures and %q, want the one from Open Food Facts before the uploaded one", k.files(), p.Image)
	}
}

func TestPicturesOfEatenPackages(t *testing.T) {
	k := start(t)
	eat := func(name, barcode string, table bool) string {
		t.Helper()
		picture := k.upload(t)
		if code, answer := k.eatPackage(t, name, barcode, table, map[string]any{"image": picture}); code != http.StatusCreated {
			t.Fatalf("%s = %d %s", name, code, answer)
		}
		return picture
	}
	mine := eat("Cookies", unknownCode, true)
	eat("Cookies", unknownCode, true) // it has one already
	if p := k.known(t, "Cookies"); p.Image != mine {
		t.Errorf("cookies = %s, want the first photo %s", p.Image, mine)
	}
	if mine = eat("Miso", misoCode, true); k.known(t, "Miso").Image == mine {
		t.Error("the photo went before the picture of Open Food Facts")
	}
	cheese := k.addProduct(t, measured("Cheese", "g", 500, 400)) // typed, without a picture
	mine = eat("Cheese", "", true)
	if p := k.known(t, "Cheese"); p.Image != mine || p.Source != cheese.Source || p.Kcal != cheese.Kcal || *p.Quantity != 400 {
		t.Errorf("cheese = %+v, want only a picture more", p)
	}
	if n := k.files(); n != 4 {
		t.Errorf("%d pictures are stored, want each photo once, and the one from Open Food Facts", n)
	}
}

func TestPackagesOfTheFridgeLearnWhatIsMissing(t *testing.T) {
	k := start(t)
	k.need(t, "Paste")
	k.buy(t, "Paste") // no nutrition, no barcode
	paste := k.known(t, "Paste")
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", paste.ID), map[string]any{"quantity": 500})
	typed := k.addProduct(t, measured("Cheese", "g", 500, 400))
	if code, answer := k.eatPackage(t, "Miso (Arche)", misoCode, false, map[string]any{"product_id": paste.ID}); code != http.StatusCreated {
		t.Fatalf("paste = %d %s", code, answer)
	}
	if code, answer := k.eatPackage(t, "Cheese", "", true, nil); code != http.StatusCreated {
		t.Fatalf("cheese = %d %s", code, answer)
	}
	k.expectLevels(t, "eaten", "Cheese have, 400 g; Paste have, 400 g")
	if p := k.known(t, "Paste"); p.Barcode != misoCode || p.Kcal != 198 || p.Source != "off" {
		t.Errorf("paste = %+v, want what the barcode says", p)
	}
	if p := k.known(t, "Cheese"); p.Kcal != typed.Kcal || p.Source != "manual" {
		t.Errorf("cheese = %+v, want what a person has typed", p)
	}

	for name, body := range map[string]map[string]any{
		"no values":                {"barcode": "4006381333931"},
		"no barcode for them":      {"source": "off", "per_100g": map[string]any{"kcal": 1, "protein": 0, "fat": 0, "carbs": 0}, "confidence": 90},
		"no confidence":            {"source": "label", "per_100g": map[string]any{"kcal": 1, "protein": 0, "fat": 0, "carbs": 0}},
		"pieces of what":           {"barcode": misoCode[:12] + "0", "unit": "pcs"},
		"more than 100 g in 100 g": {"source": "label", "per_100g": map[string]any{"kcal": 1, "protein": 60, "fat": 60, "carbs": 0}, "confidence": 90},
		"no amount":                {"barcode": misoCode, "amount": 0},
	} {
		if code, answer := k.eatPackage(t, "Tea", "", false, body); code != 422 {
			t.Errorf("%s = %d %s, want 422", name, code, answer)
		}
	}
	per100 := map[string]any{"kcal": 1, "protein": 0, "fat": 0, "carbs": 0} // the assistant copies more than it has to
	if code, answer := k.eatPackage(t, "", "", false, map[string]any{"product_id": typed.ID, "amount": 50, "source": "off", "per_100g": per100}); code != http.StatusCreated || !strings.Contains(answer, `"kcal":72`) {
		t.Errorf("a known product with values = %d %s, want its own values", code, answer)
	}
	k.remote.down.Store(true) // the table is good enough then
	if code, answer := k.eatPackage(t, "Tea", "4006381333931", true, nil); code != http.StatusCreated {
		t.Errorf("without a network = %d %s", code, answer)
	}
	k.expectLevels(t, "nothing else was added", "Cheese have, 350 g; Paste have, 400 g; Tea out")
}

// The assistant often sends the id of what was on the shopping list together with a barcode.
func TestThePlaceholderOfAShoppingListIsCheckedLikeANewProduct(t *testing.T) {
	k := start(t)
	k.need(t, "Paste")
	k.buy(t, "Paste") // no nutrition, no barcode
	paste := k.known(t, "Paste")
	values := map[string]any{"kcal": 400, "protein": 10, "fat": 10, "carbs": 60}
	for name, body := range map[string]map[string]any{
		"no confidence":       {"source": "label", "per_100g": values},
		"no barcode for them": {"source": "off", "per_100g": values, "confidence": 90},
		"pieces of what":      {"source": "label", "per_100g": values, "confidence": 90, "unit": "pcs"},
	} {
		body["product_id"] = paste.ID
		if code, answer := k.eatPackage(t, "Paste", "", false, body); code != 422 {
			t.Errorf("%s = %d %s, want 422", name, code, answer)
		}
		if p := k.known(t, "Paste"); p.HasNutrition() {
			t.Fatalf("%s: a refused request has changed the product: %+v", name, p)
		}
	}
}

func TestTheBarcodeOfAPackageGoesBeforeTheProductID(t *testing.T) {
	k := start(t)
	miso := measured("Misopaste (Arche)", "g", 300, 300)
	miso["barcode"] = misoCode
	k.addProduct(t, miso)
	k.need(t, "Paste")
	k.buy(t, "Paste")
	paste := k.known(t, "Paste")
	if code, answer := k.eatPackage(t, "Paste", misoCode, true, map[string]any{"product_id": paste.ID}); code != http.StatusCreated {
		t.Fatalf("a barcode that another product has = %d %s", code, answer)
	}
	k.expectLevels(t, "the one with the barcode was eaten", "Misopaste (Arche) have, 200 g; Paste have")

	oats := product("Oat drink", "have")
	oats["barcode"], oats["source"] = mysteryCode, "shopping" // Open Food Facts only knew the name
	other := k.addProduct(t, oats)
	if code, answer := k.eatPackage(t, "Cookies", unknownCode, true, map[string]any{"product_id": other.ID}); code != http.StatusCreated {
		t.Fatalf("another barcode than the one of the product = %d %s", code, answer)
	}
	if p := k.known(t, "Oat drink"); p.HasNutrition() || p.Barcode != mysteryCode {
		t.Errorf("oat drink = %+v, want nothing from another barcode", p)
	}
	if p := k.known(t, "Cookies"); p.Barcode != unknownCode || p.Kcal != 400 {
		t.Errorf("cookies = %+v, want a product of their own", p)
	}
}

// Once, the assistant forgot the date of an entry. The stock was set in the meantime, and then the food was subtracted from it.
func TestNothingIsChangedAfterARefusedCall(t *testing.T) {
	k := start(t)
	gouda := k.addProduct(t, measured("Gouda", "g", 300, 400))
	k.runJobs(t)
	eat := fmt.Sprintf(`POST /api/macros/diary {"product_id":%d,"amount":30`, gouda.ID)
	left := fmt.Sprintf(`PATCH /api/fridge/products/%d/stock {"quantity":200}`, gouda.ID)
	k.operate(plan(t, "Logged, 200 g are left.", 0, eat+"}", left, "GET /api/shopping"),
		plan(t, "Logged, 200 g are left.", 0, eat+`,"date":"`+today+`","person":"person1","meal":"snack"}`, left))
	k.remote.telegram.receive(partnerA, "I had 30 g of gouda, 200 g are left now")
	k.waitForMessage(t, "to 101: Logged, 200 g are left.")
	k.expectLevels(t, "what the person has said", "Gouda have, 200 g")
	for _, want := range []string{"/stocknNot called, because the change before it was refused.", "2 of 3 calls did not succeed", "GET /api/shoppingnStatus 200"} {
		if !strings.Contains(k.seen(), want) {
			t.Errorf("the assistant was not told %q", want)
		}
	}
}

// A small model logged 110 eggs with 8712 kcal, because it meant 110 g.
func TestNobodyEatsAHundredEggs(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, measured("Eggs", "pcs", 6, 10))
	entry := func(change map[string]any) map[string]any {
		body := map[string]any{"date": today, "person": "person1", "meal": "breakfast"}
		maps.Copy(body, change)
		return body
	}
	for name, body := range map[string]map[string]any{
		"a product": entry(map[string]any{"product_id": eggs.ID, "amount": 110}),
		"a package": entry(map[string]any{"name": "Chocolate", "amount": 2000, "per_100g": map[string]any{"kcal": 550, "protein": 6, "fat": 32, "carbs": 58}, "source": "label", "confidence": 90}),
		"a dish":    entry(map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 6500, "protein": 35, "fat": 28, "carbs": 60}}),
	} {
		code, answer := k.send(t, http.MethodPost, "/api/macros/diary", body)
		if code != 422 || !strings.Contains(string(answer), "kcal for one person") {
			t.Errorf("%s: status %d, %s", name, code, answer)
		}
	}
	k.expectLevels(t, "nothing was eaten", "Eggs have, 6 pcs") // and the chocolate is not there either
	shared := entry(map[string]any{"name": "Wedding cake", "percent": 5, "macros": map[string]any{"kcal": 9000, "protein": 90, "fat": 400, "carbs": 1200}})
	if code, answer := k.send(t, http.MethodPost, "/api/macros/diary", shared); code != 201 {
		t.Errorf("a part of something big: status %d, %s", code, answer)
	}
}
