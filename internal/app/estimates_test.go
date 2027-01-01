package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// slaw needs cabbage from the fridge, vinegar and garlic that are not in there, and salt to taste.
func slaw(t *testing.T, k kitchen) domain.Recipe {
	t.Helper()
	need := func(name string, amount float64, unit string) map[string]any {
		return map[string]any{"name": name, "amount": amount, "unit": unit, "store_category": "other"}
	}
	return call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Coleslaw", "servings": 2, "est_total_sec": 600, "steps": ramen["steps"],
		"ingredients": []map[string]any{need("Cabbage", 500, "g"), need("Vinegar", 2, "tbsp"), need("Garlic", 3, "pcs"), need("Salt", 0, "g")},
	})
}

func (k kitchen) knowsVinegar() {
	k.remote.gemini.eats("Vinegar", 20)
	k.remote.gemini.eats("Garlic", 150, 6, 0.5, 30, 2, 4)
	k.remote.gemini.eats("Salt", 0)
}

// estimated lists the ingredients with an estimate.
func estimated(r domain.Recipe) string {
	var names []string
	for _, i := range r.Ingredients {
		if i.IsEstimated {
			names = append(names, i.Name)
		}
	}
	return strings.Join(names, ", ")
}

// contents describes the parts of a diary entry: "Cabbage 250 g 360", with a star when it is estimated.
func contents(e domain.MacroEntry) string {
	var all []string
	for _, p := range e.Parts {
		star := ""
		if p.IsEstimated {
			star = "*"
		}
		all = append(all, fmt.Sprintf("%s%s %.0f g %.0f%s", p.Name, star, p.Grams, p.Kcal, p.Missing))
	}
	return strings.Join(all, ", ")
}

func TestEveryIngredientHasCalories(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.knowsVinegar()
	k.addProduct(t, measured("Cabbage", "g", 1000, 0)) // 144 kcal
	recipe := slaw(t, k)
	eventually(t, "the vinegar has calories", func() bool { return len(k.saved(t, recipe.ID).Nutrition.Missing) == 0 })
	recipe = k.saved(t, recipe.ID)
	if got := estimated(recipe); got != "Vinegar, Garlic" || recipe.Nutrition.Kcal != 720+6+18 || recipe.Nutrition.Source != domain.SourceMixed {
		t.Errorf("estimated %q, %+v", got, recipe.Nutrition)
	}
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); !list[0].HasNutrition || list[0].FromFridge {
		t.Errorf("list = %+v", list)
	}

	// The fridge gives only what it has, and the diary has everything.
	entry := k.eat(t, recipe, "person1", 50)
	if got := contents(entry.MacroEntry); got != "Cabbage 250 g 360, Vinegar* 15 g 3, Garlic* 6 g 9" || entry.Kcal != 372 || len(entry.Missing) != 0 {
		t.Errorf("eaten: %s, %.0f kcal, without %+v", got, entry.Kcal, entry.Missing)
	}
	k.expectLevels(t, "eaten", "Cabbage have, 500 g")
	if receipt := k.change(t, http.MethodPatch, "dishes", *entry.DishID, parts(map[string]any{"id": partID(t, entry.MacroEntry, "Garlic"), "grams": 24})); receipt.Entries[0].Kcal != 381 {
		t.Errorf("more garlic: %+v", receipt)
	}

	// Somebody buys it, and the label knows better than an estimate.
	k.addProduct(t, measured("Vinegar", "ml", 500, 500)) // 144 kcal as well
	if got := contents(k.entries(t)[0]); got != "Cabbage 250 g 360, Vinegar 15 g 22, Garlic* 12 g 18" {
		t.Errorf("with the bottle: %s", got)
	}
	if got := estimated(k.saved(t, recipe.ID)); got != "Garlic" {
		t.Errorf("estimated is now %q", got)
	}
}

func TestNobodyAsksTwiceWhatSugarHas(t *testing.T) {
	k := start(t)
	k.remote.gemini.eats("Eggs", 150, 12, 10, 1, 0, 55)
	k.remote.gemini.eats("Ramen noodles", 350, 12, 2, 70, 3)
	k.remote.gemini.set(ramenJSON(t), nil)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if recipe.Nutrition.Kcal == 0 || len(recipe.Nutrition.Missing) > 0 || k.remote.gemini.questions() != 1 {
		t.Errorf("a new recipe has %+v at once", recipe.Nutrition)
	}
	before := strings.Count(strings.Join(k.remote.gemini.all, "\n"), "piece_grams")
	again := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if now := strings.Count(strings.Join(k.remote.gemini.all, "\n"), "piece_grams"); again.Nutrition.Kcal != recipe.Nutrition.Kcal || now != before {
		t.Errorf("%d questions about the same food, and then %d", before, now)
	}
}

// The calories of a dinner were missing when Gemini was overloaded. They come later, also in the diary.
func TestCaloriesThatComeLater(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(503))
	k.addProduct(t, measured("Cabbage", "g", 1000, 0))
	recipe := slaw(t, k)
	entry := k.eat(t, recipe, "person1", 100)
	if got := contents(entry.MacroEntry); got != "Cabbage 500 g 720, Vinegar 0 g 0product, Garlic 0 g 0product" && !strings.Contains(got, "Garlic 0 g 0product") {
		t.Errorf("without Gemini: %s", got)
	}
	k.remote.gemini.set("", nil)
	k.knowsVinegar()
	k.runJobs(t)
	eventually(t, "the diary has all calories", func() bool { return k.entries(t)[0].Kcal == 744 })
	if got := contents(k.entries(t)[0]); got != "Cabbage 500 g 720, Vinegar* 30 g 6, Garlic* 12 g 18" {
		t.Errorf("later: %s", got)
	}
}

func TestTheDishOnTheStoveHasWhatIsEstimated(t *testing.T) {
	k := start(t)
	k.addProduct(t, measured("Cabbage", "g", 1000, 0))
	recipe := slaw(t, k)
	call[any](t, k, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": recipe.ID})
	k.knowsVinegar()
	k.runJobs(t)
	used := func() string {
		var all []string
		for _, u := range k.active(t).Session.Used {
			all = append(all, fmt.Sprintf("%s %.0f g %.0f", u.Name, u.Grams, u.Kcal))
		}
		return strings.Join(all, ", ")
	}
	eventually(t, "the vinegar is in the pot", func() bool { return used() == "Cabbage 500 g 720, Vinegar 30 g 6, Garlic 12 g 18" })
	vinegar := k.active(t).Session.Used[1]
	if !vinegar.IsEstimated || vinegar.ProductID != nil {
		t.Errorf("vinegar = %+v", vinegar)
	}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", vinegar.ID), map[string]any{"grams": 60})
	if got := k.saved(t, recipe.ID).Ingredients[1]; got.Amount != 4 || got.Unit != "tbsp" || used() != "Cabbage 500 g 720, Vinegar 60 g 12, Garlic 12 g 18" {
		t.Errorf("the recipe has %+v, and the pot %s", got, used())
	}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", recipe.ID), map[string]any{"ingredients": []map[string]any{{"id": recipe.Ingredients[2].ID, "amount": 1}}})
	if got := used(); got != "Cabbage 500 g 720, Vinegar 60 g 12, Garlic 4 g 6" {
		t.Errorf("less garlic: %s", got)
	}
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 50}})
	for _, e := range k.entries(t) {
		if got := contents(e); got != "Cabbage 250 g 360, Vinegar* 30 g 6, Garlic* 2 g 3" {
			t.Errorf("%s has eaten %s", e.Person, got)
		}
	}
}

// What was only checked off on the shopping list has calories, too.
func TestProductsWithoutValuesAreEstimated(t *testing.T) {
	k := start(t)
	k.remote.gemini.eats("Lentils", 340, 24, 1.5, 50, 11)
	call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": "Lentils", "store_category": "pantry"})
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/shopping/%d", k.shopping(t)[0].ID), map[string]any{"is_bought": true})
	k.runJobs(t)
	eventually(t, "lentils have calories", func() bool { return k.known(t, "Lentils").Kcal == 340 })
	if p := k.known(t, "Lentils"); p.Source != domain.SourceEstimate || *p.Confidence != 80 || *p.Fiber != 11 || p.StockStatus != "have" {
		t.Errorf("lentils = %+v", p)
	}
}

func TestAnImprovisationHasWhatIsEstimated(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.gemini.eats("Tahini", 600, 20, 55, 10, 8)
	dish := call[domain.Improvisation](t, k, http.MethodPost, improvisations, map[string]any{"title": "Dip"})
	k.notes(t, dish.ID, "I take 50 g of tahini", "Dip", "0 0 Tahini set 50 g 50 g")
	eventually(t, "the tahini has calories", func() bool { return k.improvisation(t, dish.ID).Nutrition.Kcal == 300 })
	if i := k.improvisation(t, dish.ID); len(i.Unknown) > 0 || !i.Ingredients[0].IsEstimated {
		t.Errorf("unknown = %v, %+v", i.Unknown, i.Ingredients)
	}
	k.ate(t, dish.ID, 50)
	k.clock.Set(k.clock.Now().Add(time.Minute))
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", dish.ID), map[string]any{"ingredients": []map[string]any{{"id": k.improvisation(t, dish.ID).Ingredients[0].ID, "amount": 100}}})
	for _, e := range k.entries(t) {
		if got := contents(e); got != "Tahini* 50 g 300" {
			t.Errorf("%s has eaten %s", e.Person, got)
		}
	}
}
