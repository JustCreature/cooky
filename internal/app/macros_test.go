package app_test

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

const today = "2026-12-25"

func (k kitchen) log(t *testing.T, entry map[string]any) {
	t.Helper()
	body := map[string]any{"date": today, "person": "me", "meal": "lunch"}
	for key, value := range entry {
		body[key] = value
	}
	call[any](t, k, http.MethodPost, "/api/macros/diary", body)
}

// diary lists today as "person meal name amount kcal", with one line per entry.
func (k kitchen) diary(t *testing.T) string {
	t.Helper()
	var out []string
	for _, e := range call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil) {
		out = append(out, fmt.Sprintf("%s %s %s %s %.0f", e.Person, e.Meal, e.Name, e.Amount, e.Kcal))
	}
	return strings.Join(out, "\n")
}

func TestFoodDiary(t *testing.T) {
	k := start(t)
	tofu := k.addProduct(t, product("Tofu", "have")) // 144 kcal, P 15
	egg := product("Eggs", "have")
	egg["default_unit"], egg["grams_per_piece"], egg["kcal_100g"] = "pcs", 60, 150
	eggs := k.addProduct(t, egg)
	noodles := product("Ramen noodles", "have")
	noodles["kcal_100g"] = 350
	k.addProduct(t, noodles)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen) // 200 g noodles, 2 eggs

	k.log(t, map[string]any{"product_id": tofu.ID, "amount": 150})
	k.log(t, map[string]any{"product_id": eggs.ID, "amount": 2, "unit": "pcs", "meal": "breakfast"})
	k.log(t, map[string]any{"recipe_id": recipe.ID, "percent": 55, "meal": "dinner"})
	k.log(t, map[string]any{"name": "Croissant", "macros": map[string]any{"kcal": 230, "protein": 5, "fat": 12, "carbs": 26}, "person": "wife"})
	k.log(t, map[string]any{"name": "Apple", "macros": map[string]any{"kcal": 80, "protein": 0, "fat": 0, "carbs": 20}, "date": "2026-12-24"})

	want := "me lunch Tofu 150 g 216\nme breakfast Eggs 2 pcs 180\nme dinner Spicy Miso Ramen 55% 484\nwife lunch Croissant  230"
	if got := k.diary(t); got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	totals := call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from=2026-12-01&to=2026-12-31", nil)
	if len(totals) != 3 || totals[0].Date != "2026-12-24" || math.Round(totals[1].Kcal) != 880 || totals[2].Person != "wife" {
		t.Errorf("totals = %+v", totals)
	}

	entry := call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil)[0]
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/macros/diary/%d", entry.ID), nil)
	if got := k.diary(t); strings.Contains(got, "Tofu") {
		t.Errorf("after removing tofu: %s", got)
	}
}

func TestRecipeNutritionNamesWhatIsMissing(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Eggs", "have")) // the weight of one egg is unknown
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	if got := recipe.Nutrition; got.Kcal != 0 || strings.Join(got.Missing, ",") != "Ramen noodles,Eggs" {
		t.Errorf("nutrition = %+v", got)
	}
	hasNutrition := func() bool {
		return call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)[0].HasNutrition
	}
	if hasNutrition() {
		t.Error("the list says that this recipe can be logged")
	}
	noodles := product("Ramen Noodles", "have")
	noodles["source"] = "shopping" // just bought, nobody has entered its nutrition
	noodles["kcal_100g"], noodles["protein_100g"], noodles["fat_100g"], noodles["carbs_100g"] = 0, 0, 0, 0
	bought := k.addProduct(t, noodles)
	if hasNutrition() {
		t.Error("the list says that this recipe can be logged, but nothing is known about the noodles")
	}
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", bought.ID), product("Ramen Noodles", "have"))
	if !hasNutrition() {
		t.Error("the list does not know that this recipe can be logged now")
	}
	recipe = call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	if got := recipe.Nutrition; got.Kcal != 288 || got.Protein != 30 || strings.Join(got.Missing, ",") != "Eggs" {
		t.Errorf("nutrition = %+v", got)
	}
}

func TestDiaryRefusesEntriesWithoutNumbers(t *testing.T) {
	k := start(t)
	empty := product("Salt", "have")
	empty["kcal_100g"], empty["protein_100g"], empty["fat_100g"], empty["carbs_100g"] = 0, 0, 0, 0
	empty["source"] = "shopping" // nobody has entered its nutrition yet
	salt := k.addProduct(t, empty)
	tofu := k.addProduct(t, product("Tofu", "have"))
	kcal := map[string]any{"kcal": 800, "protein": 9, "fat": 9, "carbs": 9}
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	for name, tc := range map[string]struct {
		body map[string]any
		code int
	}{
		"nothing chosen":           {map[string]any{}, 422},
		"no calories":              {map[string]any{"name": "Cake"}, 422},
		"no amount":                {map[string]any{"product_id": tofu.ID}, 422},
		"piece without weight":     {map[string]any{"product_id": tofu.ID, "amount": 1, "unit": "pcs"}, 422},
		"unknown nutrition":        {map[string]any{"product_id": salt.ID, "amount": 5}, 422},
		"unknown recipe macros":    {map[string]any{"recipe_id": recipe.ID, "percent": 50}, 422},
		"no part of a dish":        {map[string]any{"name": "Cake", "macros": kcal, "percent": 0}, 422},
		"two kinds of values":      {map[string]any{"name": "Cake", "amount": 50, "macros": kcal, "per_100g": kcal}, 422},
		"per 100 g, but no amount": {map[string]any{"name": "Cake", "per_100g": kcal}, 422},
		"pieces per 100 g":         {map[string]any{"name": "Cake", "per_100g": kcal, "amount": 2, "unit": "pcs"}, 422},
		"nobody is sure":           {map[string]any{"name": "Cake", "macros": kcal, "source": "label"}, 422},
		"no part of a product":     {map[string]any{"product_id": tofu.ID, "amount": 5, "percent": 0}, 422},
		"unknown product":          {map[string]any{"product_id": 99, "amount": 5}, 404},
		"not a date":               {map[string]any{"name": "Cake", "date": "25.12."}, 422},
	} {
		body := map[string]any{"date": today, "person": "me", "meal": "lunch"}
		for key, value := range tc.body {
			body[key] = value
		}
		if code, answer := k.send(t, http.MethodPost, "/api/macros/diary", body); code != tc.code {
			t.Errorf("%s = %d %s", name, code, answer)
		}
	}
	if code, _ := k.send(t, http.MethodGet, "/api/macros/totals?from=2026-01-01&to=2036-01-01", nil); code != 422 {
		t.Errorf("ten years = %d, want 422", code)
	}
}

func TestGoals(t *testing.T) {
	k := start(t)
	call[any](t, k, http.MethodPut, "/api/household/me", map[string]any{
		"display_name": "Alex", "goals": map[string]any{"kcal": 2300, "protein": 140, "fat": 70, "carbs": 260},
	})
	people := call[[]domain.Profile](t, k, http.MethodGet, "/api/household", nil)
	if len(people) != 2 || people[0].DisplayName != "Alex" || people[0].Goals.Kcal != 2300 || people[1].Goals.Kcal != 2000 {
		t.Errorf("people = %+v", people)
	}
}

// sure is the confidence in percent, or -1 when it is not known.
func sure(o domain.Origin) int {
	if o.Confidence == nil {
		return -1
	}
	return *o.Confidence
}

func TestEveryCalorieHasASourceAndAConfidence(t *testing.T) {
	k := start(t)
	noodles := product("Ramen noodles", "have") // 144 kcal per 100 g, 200 g in the recipe
	noodles["source"], noodles["confidence"] = "estimate", 70
	k.addProduct(t, noodles)
	egg := product("Eggs", "have") // 2 pieces of 50 g in the recipe
	egg["default_unit"], egg["grams_per_piece"], egg["confidence"] = "pcs", 50, 20
	if eggs := k.addProduct(t, egg); eggs.Source != "manual" || sure(eggs.Origin) != 100 { // what people type is not a guess
		t.Errorf("typed product = %+v", eggs.Origin)
	}
	bought := product("Foil", "have")
	bought["source"], bought["confidence"] = "shopping", 50
	if foil := k.addProduct(t, bought); sure(foil.Origin) != -1 {
		t.Errorf("a product without nutrition has the confidence %d", sure(foil.Origin))
	}

	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	if o := recipe.Nutrition.Origin; o.Source != "mixed" || sure(o) != 80 { // two thirds of the calories at 70 %, one third at 100 %
		t.Errorf("recipe = %s %d%%, want mixed 80%%", o.Source, sure(o))
	}

	call[any](t, k, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": recipe.ID})
	session := k.active(t).Session
	if len(session.Used) != 2 || session.Used[0].Source != "estimate" || sure(session.Used[0].Origin) != 70 {
		t.Fatalf("used = %+v", session.Used)
	}
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{
		"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "me_percent": 100},
	})
	k.log(t, map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 432, "protein": 0, "fat": 0, "carbs": 0}, "source": "estimate", "confidence": 50})
	k.log(t, map[string]any{"name": "Croissant", "macros": map[string]any{"kcal": 230, "protein": 5, "fat": 12, "carbs": 26}, "person": "wife"})

	var got []string
	for _, e := range call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil) {
		got = append(got, fmt.Sprintf("%s %s %d", e.Name, e.Source, sure(e.Origin)))
	}
	for _, d := range call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from="+today+"&to="+today, nil) {
		got = append(got, fmt.Sprintf("%s %s %d", d.Person, d.Source, sure(d.Origin)))
	}
	want := "Spicy Miso Ramen mixed 80, Döner estimate 50, Croissant manual 100, me mixed 65, wife manual 100"
	if strings.Join(got, ", ") != want {
		t.Errorf("origins =\n%s\nwant\n%s", strings.Join(got, ", "), want)
	}
}

func TestCorrectingADiaryEntry(t *testing.T) {
	k := start(t)
	k.log(t, map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 650, "protein": 35, "fat": 28, "carbs": 60}, "source": "estimate", "confidence": 55})
	entry := func() domain.MacroEntry {
		return call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil)[0]
	}
	path := fmt.Sprintf("/api/macros/diary/%d", entry().ID)
	call[any](t, k, http.MethodPatch, path, map[string]any{"meal": "dinner", "name": " Dürüm "})
	if e := entry(); e.Name != "Dürüm" || e.Meal != "dinner" || e.Person != "me" || e.Kcal != 650 || sure(e.Origin) != 55 {
		t.Errorf("another name and meal changed the calories: %+v", e)
	}
	call[any](t, k, http.MethodPatch, path, map[string]any{"macros": map[string]any{"kcal": 800, "protein": 40, "fat": 35, "carbs": 70}})
	if e := entry(); e.Kcal != 800 || e.Protein != 40 || e.Source != "manual" || sure(e.Origin) != 100 {
		t.Errorf("corrected = %+v", e)
	}
	call[any](t, k, http.MethodPatch, path, map[string]any{"amount": " 1 piece "})
	call[any](t, k, http.MethodPatch, path, map[string]any{"name": "Dürüm"})
	if e := entry(); e.Amount != "1 piece" || e.Kcal != 800 {
		t.Errorf("with a portion = %+v", e)
	}
	call[any](t, k, http.MethodPatch, path, map[string]any{"amount": ""})
	if e := entry(); e.Amount != "" {
		t.Errorf("portion = %q, want none", e.Amount)
	}
	if code, _ := k.send(t, http.MethodPatch, "/api/macros/diary/99", map[string]any{"name": "Nothing"}); code != 404 {
		t.Errorf("an entry that does not exist = %d, want 404", code)
	}
}
