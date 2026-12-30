package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// eatenParts describes the dishes of today: "person1 70% 700: Noodles 140/200 g, Eggs 0/120 g".
func (k kitchen) eatenParts(t *testing.T) string {
	t.Helper()
	var lines []string
	for _, e := range k.entries(t) {
		var parts []string
		for _, p := range e.Parts {
			parts = append(parts, fmt.Sprintf("%s %g/%g g", p.Name, p.Grams, p.InDish))
		}
		lines = append(lines, fmt.Sprintf("%s %s %.0f: %s", e.Person, e.Amount, e.Kcal, strings.Join(parts, ", ")))
	}
	return strings.Join(lines, "\n")
}

func (k kitchen) expectParts(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := k.eatenParts(t); got != strings.Join(want, "\n") {
		t.Errorf("%s:\n%s\nwant\n%s", when, got, strings.Join(want, "\n"))
	}
}

func partID(t *testing.T, e domain.MacroEntry, name string) int64 {
	t.Helper()
	at := slices.IndexFunc(e.Parts, func(p domain.DishPart) bool { return p.Name == name })
	if at < 0 {
		t.Fatalf("%s has no %s: %+v", e.Name, name, e.Parts)
	}
	return e.Parts[at].ID
}

// noodleDinner is 200 of 500 g noodles (700 kcal) and 120 of 360 g eggs (180 kcal), cooked and shared 70/30.
func noodleDinner(t *testing.T) (kitchen, domain.Recipe) {
	t.Helper()
	k := start(t)
	eggs, noodles := measured("Eggs", "pcs", 6, 0), measured("Ramen noodles", "g", 500, 0)
	eggs["kcal_100g"], noodles["kcal_100g"] = 150, 350
	k.addProduct(t, eggs)
	k.addProduct(t, noodles)
	k.addProduct(t, measured("Tofu", "g", 400, 0)) // 144 kcal
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{
		"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 70},
	})
	return k, recipe
}

func TestWhatSomebodyLeftIsNotInTheirDiary(t *testing.T) {
	k, recipe := noodleDinner(t)
	k.expectParts(t, "cooked", "person1 70% 616: Ramen noodles 140/200 g, Eggs 84/120 g", "person2 30% 264: Ramen noodles 60/200 g, Eggs 36/120 g")
	const fridge = "Eggs have, 4 pcs; Ramen noodles have, 300 g; Tofu have, 400 g"
	k.expectLevels(t, "cooked", fridge)

	first := k.entries(t)[0]
	if first.RecipeID == nil || *first.RecipeID != recipe.ID || first.DishID == nil || first.Percent == nil || *first.Percent != 70 {
		t.Errorf("entry = %+v, want its recipe, dish and portion", first)
	}
	k.correct(t, first.ID, map[string]any{"parts": []map[string]any{{"id": partID(t, first, "Eggs"), "grams": 0}, {"id": partID(t, first, "Ramen noodles"), "grams": 100}}})
	k.expectParts(t, "no eggs", "person1 70% 350: Ramen noodles 100/200 g, Eggs 0/120 g", "person2 30% 264: Ramen noodles 60/200 g, Eggs 36/120 g")
	k.correct(t, first.ID, map[string]any{"percent": 35})
	k.expectParts(t, "half of that", "person1 35% 175: Ramen noodles 50/200 g, Eggs 0/120 g", "person2 30% 264: Ramen noodles 60/200 g, Eggs 36/120 g")
	k.correct(t, first.ID, map[string]any{"times": 2})
	k.correct(t, k.entries(t)[1].ID, map[string]any{"meal": "snack", "amount": "a little"}) // the portion of a dish is its percent
	k.expectParts(t, "twice", "person1 70% 350: Ramen noodles 100/200 g, Eggs 0/120 g", "person2 30% 264: Ramen noodles 60/200 g, Eggs 36/120 g")
	k.expectLevels(t, "what somebody left is still gone", fridge)
	totals := call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from="+today+"&to="+today, nil)
	if len(totals) != 2 || totals[0].Kcal != 350 {
		t.Errorf("totals = %+v", totals)
	}
}

func TestCorrectingADishCorrectsItForBothAndInTheFridge(t *testing.T) {
	k, recipe := noodleDinner(t)
	first := k.entries(t)[0]
	noodles, eggs := partID(t, first, "Ramen noodles"), partID(t, first, "Eggs")
	k.correct(t, first.ID, map[string]any{"parts": []map[string]any{{"id": noodles, "grams": 50}}}) // a quarter of the noodles
	dish := fmt.Sprintf("/api/macros/dishes/%d", *first.DishID)
	fix := func(parts ...map[string]any) { call[any](t, k, http.MethodPatch, dish, map[string]any{"parts": parts}) }

	fix(map[string]any{"id": noodles, "grams": 100}, map[string]any{"id": eggs, "grams": 0})
	k.expectParts(t, "fewer noodles, no eggs", "person1 70% 88: Ramen noodles 25/100 g", "person2 30% 105: Ramen noodles 30/100 g")
	k.expectLevels(t, "fewer noodles, no eggs", "Eggs have, 6 pcs; Ramen noodles have, 400 g; Tofu have, 400 g")

	tofu := k.known(t, "Tofu")
	fix(map[string]any{"product_id": tofu.ID, "grams": 200}, map[string]any{"id": noodles, "grams": 150})
	k.expectParts(t, "with tofu", "person1 70% 333: Ramen noodles 37.5/150 g, Tofu 140/200 g", "person2 30% 244: Ramen noodles 45/150 g, Tofu 60/200 g")
	k.expectLevels(t, "with tofu", "Eggs have, 6 pcs; Ramen noodles have, 350 g; Tofu have, 200 g")
	fix(map[string]any{"product_id": tofu.ID, "grams": 100}) // the same tofu, and not some more
	k.expectLevels(t, "less tofu", "Eggs have, 6 pcs; Ramen noodles have, 350 g; Tofu have, 300 g")

	if got := k.saved(t, recipe.ID); written(got) != written(recipe) {
		t.Errorf("recipe = %s, want it as it was", written(got))
	}
	for what, c := range map[string]struct {
		path string
		body map[string]any
		want int
	}{
		"unknown part":            {dish, map[string]any{"parts": []map[string]any{{"id": 99, "grams": 1}}}, 404},
		"no part at all":          {dish, map[string]any{"parts": []map[string]any{{"grams": 1}}}, 422},
		"unknown part of a meal":  {fmt.Sprintf("/api/macros/diary/%d", first.ID), map[string]any{"parts": []map[string]any{{"id": 99, "grams": 1}}}, 404},
		"portion and other value": {fmt.Sprintf("/api/macros/diary/%d", first.ID), map[string]any{"percent": 50, "times": 2}, 422},
	} {
		if code, answer := k.send(t, http.MethodPatch, c.path, c.body); code != c.want {
			t.Errorf("%s = %d %s, want %d", what, code, answer, c.want)
		}
	}
}

func TestACorrectionOfADishCanNameTheSamePartTwice(t *testing.T) {
	k, _ := noodleDinner(t)
	first := k.entries(t)[0]
	products := map[string]int64{}
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		products[p.Name] = p.ID
	}
	tofu := func(grams float64) map[string]any {
		return map[string]any{"product_id": products["Tofu"], "grams": grams}
	}
	noodles := map[string]any{"product_id": products["Ramen noodles"], "grams": 300}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/macros/dishes/%d", *first.DishID), map[string]any{
		"parts": []map[string]any{tofu(200), tofu(100), noodles, {"id": partID(t, first, "Ramen noodles"), "grams": 100}},
	})
	k.expectParts(t, "the last word counts", "person1 70% 472: Ramen noodles 70/100 g, Eggs 84/120 g, Tofu 70/100 g", "person2 30% 202: Ramen noodles 30/100 g, Eggs 36/120 g, Tofu 30/100 g")
	k.expectLevels(t, "taken once", "Eggs have, 4 pcs; Ramen noodles have, 400 g; Tofu have, 300 g")

	for _, grams := range []float64{0, 100} { // of a dish that nobody has cooked
		if code, answer := k.send(t, http.MethodPatch, "/api/macros/dishes/99", map[string]any{"parts": []map[string]any{tofu(grams)}}); code != 404 {
			t.Errorf("%g g in an unknown dish = %d %s, want 404", grams, code, answer)
		}
	}
	k.expectLevels(t, "nothing for an unknown dish", "Eggs have, 4 pcs; Ramen noodles have, 400 g; Tofu have, 300 g")
}

func TestNobodyEatsMoreThanTheDish(t *testing.T) {
	k, _ := noodleDinner(t)
	first := k.entries(t)[0]
	for name, change := range map[string]map[string]any{
		"140%":            {"times": 2},
		"10 kg of a part": {"parts": []map[string]any{{"id": partID(t, first, "Ramen noodles"), "grams": 10000}}},
	} {
		if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", first.ID), change); code != 422 {
			t.Errorf("%s = %d %s, want 422", name, code, answer)
		}
	}
	k.expectParts(t, "as before", "person1 70% 616: Ramen noodles 140/200 g, Eggs 84/120 g", "person2 30% 264: Ramen noodles 60/200 g, Eggs 36/120 g")
	k.log(t, map[string]any{"name": "Crisps", "macros": map[string]any{"kcal": 500, "protein": 6, "fat": 30, "carbs": 50}})
	list := k.entries(t)
	for times, want := range map[float64]int{50: 422, 2: 200} {
		if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", list[len(list)-1].ID), map[string]any{"times": times}); code != want {
			t.Errorf("%g times the crisps = %d %s, want %d", times, code, answer, want)
		}
	}
}

func TestTheDiaryKeepsADishWithoutItsRecipe(t *testing.T) {
	k, recipe := noodleDinner(t)
	before := k.eatenParts(t)
	k.edit(t, recipe.ID, map[string]any{"title": "Diet Ramen", "ingredients": []map[string]any{{"id": recipe.Ingredients[0].ID, "amount": 20}}})
	if got := k.eatenParts(t); got != before {
		t.Errorf("after a change of the recipe:\n%s\nwant\n%s", got, before)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	first := k.entries(t)[0]
	if got := k.eatenParts(t); got != before || first.RecipeID != nil || first.Name != "Spicy Miso Ramen" {
		t.Errorf("without the recipe:\n%s\nwant\n%s", got, before)
	}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/macros/dishes/%d", *first.DishID), map[string]any{"parts": []map[string]any{{"id": partID(t, first, "Eggs"), "grams": 0}}})
	k.expectLevels(t, "corrected without the recipe", "Eggs have, 6 pcs; Ramen noodles have, 300 g; Tofu have, 400 g")
}

// Most dishes are logged with a sentence, one person after the other.
func TestPeopleEatFromTheSameDish(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.log(t, map[string]any{"recipe_id": recipe.ID, "percent": 50})
	k.edit(t, recipe.ID, map[string]any{"ingredients": []map[string]any{{"id": recipe.Ingredients[0].ID, "amount": 500}}}) // for the next time
	k.log(t, map[string]any{"recipe_id": recipe.ID, "percent": 50, "person": "person2"})
	k.expectParts(t, "logged", "person1 50% 440: Ramen noodles 100/200 g, Eggs 60/120 g", "person2 50% 440: Ramen noodles 100/200 g, Eggs 60/120 g")
	both := k.entries(t)
	if *both[0].DishID != *both[1].DishID {
		t.Error("two dishes, want one")
	}
	tomorrow := map[string]any{"date": "2026-12-26", "person": "person1", "meal": "lunch", "recipe_id": recipe.ID, "percent": 100}
	if next := call[domain.MacroEntry](t, k, http.MethodPost, "/api/macros/diary", tomorrow); *next.DishID == *both[0].DishID || next.Parts[0].InDish != 500 {
		t.Errorf("the next day = %+v, want a new dish", next)
	}

	// Whoever types calories knows better, but then the parts do not add up to them any more.
	k.correct(t, both[0].ID, map[string]any{"macros": map[string]any{"kcal": 300, "protein": 1, "fat": 1, "carbs": 1}})
	k.expectParts(t, "typed", "person1 50% 300: ", "person2 50% 440: Ramen noodles 100/200 g, Eggs 60/120 g")
	if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", both[0].ID), map[string]any{"percent": 20}); code != 422 {
		t.Errorf("portion of what is no dish = %d, want 422", code)
	}
}

// Finishing without logging, and telling the bot later who has eaten what.
func TestADishIsLoggedAsItWasCooked(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.cook(t, recipe)
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", k.active(t).Session.Used[0].ID), map[string]any{"grams": 100, "only_this_time": true})
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	k.log(t, map[string]any{"recipe_id": recipe.ID, "percent": 100})
	k.expectParts(t, "logged later", "person1 100% 530: Ramen noodles 100/100 g, Eggs 120/120 g")
}
