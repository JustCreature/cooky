package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) plan(t *testing.T, recipe domain.Recipe, planned bool) {
	t.Helper()
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", recipe.ID), map[string]any{"is_planned": planned})
}

// needs describes the shopping list, for example "Eggs 2 pcs (Spicy Miso Ramen)". A bought item has a tick.
func (k kitchen) needs(t *testing.T) string {
	t.Helper()
	var lines []string
	for _, i := range k.shopping(t) {
		line := strings.TrimSpace(i.Name + " " + i.Quantity)
		if i.RecipeTitle != "" {
			line += " (" + i.RecipeTitle + ")"
		}
		if i.IsBought {
			line += " ✓"
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return strings.Join(lines, ", ")
}

func (k kitchen) saved(t *testing.T, id int64) domain.Recipe {
	t.Helper()
	return call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", id), nil)
}

var carbonara = map[string]any{
	"title": "Carbonara", "servings": 2, "est_total_sec": 900,
	"steps": []map[string]any{{"title": "Boil pasta", "text": "Boil until al dente.", "est_timer_sec": 600}},
	"ingredients": []map[string]any{
		{"name": "Eggs", "amount": 3, "unit": "pcs", "store_category": "protein"},
		{"name": "Spaghetti", "amount": 250, "unit": "g", "store_category": "pantry"},
	},
}

func TestPlanningARecipeFillsTheShoppingListAndBack(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Spaghetti", "have"))
	first := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	second := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", carbonara)
	if got := k.needs(t); got != "" {
		t.Errorf("before planning = %q", got)
	}
	k.plan(t, first, true)
	k.plan(t, first, true) // tapped twice
	k.plan(t, second, true)
	call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": "Eggs", "quantity": "2 pcs"}) // for breakfast
	if got := k.needs(t); got != "Eggs 2 pcs, Eggs 2 pcs (Spicy Miso Ramen), Eggs 3 pcs (Carbonara), Ramen noodles 200 g (Spicy Miso Ramen)" {
		t.Errorf("planned = %q", got)
	}
	if !k.saved(t, first.ID).IsPlanned {
		t.Error("the recipe does not say that it is planned")
	}

	k.buy(t, "Ramen noodles")
	k.plan(t, first, false)
	if got := k.needs(t); got != "Eggs 2 pcs, Eggs 3 pcs (Carbonara), Ramen noodles 200 g ✓" {
		t.Errorf("off the plan = %q, want the wish for breakfast and what was bought to stay", got)
	}
	if got := k.saved(t, first.ID); got.IsPlanned || got.Title != "Spicy Miso Ramen" {
		t.Errorf("recipe = %+v, want it in the library, not planned", got.RecipeSummary)
	}

	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", second.ID), map[string]any{"is_favorite": true})
	if got := k.saved(t, second.ID); !got.IsPlanned || !got.IsFavorite {
		t.Errorf("a new favorite = %+v, want it to stay planned", got.RecipeSummary)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", second.ID), nil)
	if got := k.needs(t); got != "Eggs 2 pcs, Ramen noodles 200 g ✓" {
		t.Errorf("after deleting = %q", got)
	}
	if code, _ := k.send(t, http.MethodPatch, "/api/recipes/99", map[string]any{"is_planned": true}); code != 404 {
		t.Errorf("unknown recipe = %d, want 404", code)
	}
}

func TestACookedDishIsOffThePlan(t *testing.T) {
	k := start(t)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.plan(t, recipe, true)
	k.buy(t, "Eggs")
	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned"})
	if got := k.saved(t, recipe.ID); !got.IsPlanned {
		t.Error("a dish that was not finished is off the plan")
	}
	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	if got := k.saved(t, recipe.ID); got.IsPlanned || !got.IsCooked {
		t.Errorf("after cooking = %+v", got.RecipeSummary)
	}
	if got := k.needs(t); got != "Eggs 2 pcs ✓" {
		t.Errorf("shopping list = %q, want nothing open for a dish that is done", got)
	}
	k.plan(t, recipe, true) // once more, and the eggs are at home now
	if got := k.needs(t); got != "Eggs 2 pcs ✓, Ramen noodles 200 g (Spicy Miso Ramen)" {
		t.Errorf("planned again = %q", got)
	}
}

func TestPlanningFromTelegram(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/cook ramen")
	k.waitForMessage(t, "Not in the kitchen:\n• Ramen noodles 200 g\n• Eggs 2 pcs\n\nWrite \"plan it\" to put this on the shopping list.")
	if got := k.needs(t); got != "" {
		t.Errorf("shopping list = %q before anybody planned", got)
	}

	k.operate(plan(t, "Planned.", 0, `PATCH /api/recipes/1 {"is_planned":true}`))
	k.remote.telegram.receive(partnerA, "plan it")
	k.waitForMessage(t, "to 101: Planned.")
	if question := strings.ReplaceAll(k.remote.gemini.askedAbout("You are the assistant of Kitchen Hub"), `\`, ""); !strings.Contains(question, `"title":"Spicy Miso Ramen"`) ||
		!strings.Contains(question, "PATCH /api/recipes/{id}") {
		t.Error("the assistant does not know the recipes or how to plan them")
	}
	call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": "Foil"})
	k.remote.telegram.receive(partnerA, "/list")
	k.waitForMessage(t, "to 101: Shopping list:\n• Foil\n\nFor Spicy Miso Ramen:\n")
	k.waitForMessage(t, "• Eggs 2 pcs")
}

func TestARecipeKnowsWhatWasBoughtForItUnderAnotherName(t *testing.T) {
	k := start(t)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", carbonara)
	k.plan(t, recipe, true)
	bio := k.addProduct(t, product("Bio-Eier (Alnatura)", "out"))
	if _, err := k.conn.ExecContext(t.Context(), "UPDATE shopping_items SET product_id = ? WHERE name = 'Eggs'", bio.ID); err != nil { // as from a photo
		t.Fatal(err)
	}
	k.buy(t, "Eggs")
	k.plan(t, recipe, false)
	k.plan(t, recipe, true)
	if got := k.needs(t); got != "Eggs 3 pcs ✓, Spaghetti 250 g (Carbonara)" {
		t.Errorf("shopping list = %q, but the eggs are at home", got)
	}
}

func TestSeveralItemsAreCheckedOffAtOnce(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, product("Eggs", "out"))
	k.plan(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", carbonara), true) // its eggs know the product
	renamed := product("Bio-Eier (Alnatura)", "out")
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", eggs.ID), renamed)
	k.need(t, "Eggs") // typed by somebody, and nothing in the fridge has that name now
	var ids []int64
	for _, i := range k.shopping(t) {
		if i.Name == "Eggs" {
			ids = append(ids, i.ID)
		}
	}
	change := func(bought bool, ids ...int64) int {
		code, _ := k.send(t, http.MethodPatch, "/api/shopping", map[string]any{"ids": ids, "is_bought": bought})
		return code
	}
	if code := change(true, append(ids, 99)...); code != 404 {
		t.Errorf("with an unknown item = %d, want 404", code)
	}
	if got := k.needs(t); strings.Contains(got, "✓") {
		t.Errorf("list = %q, want nothing bought after the error", got)
	}
	if code := change(true, ids...); code != 204 {
		t.Errorf("code = %d", code)
	}
	if got := k.needs(t); got != "Eggs 3 pcs (Carbonara) ✓, Eggs ✓, Spaghetti 250 g (Carbonara)" {
		t.Errorf("list = %q", got)
	}
	if got := k.stock(t); got != "Bio-Eier (Alnatura) have" {
		t.Errorf("fridge = %q, want no second product", got)
	}
	if code := change(false, ids...); code != 204 || strings.Contains(k.needs(t), "✓") {
		t.Errorf("put back = %d, %s", code, k.needs(t))
	}
}

func TestChangesOfARecipe(t *testing.T) {
	k := start(t)
	if code, _ := k.send(t, http.MethodPatch, "/api/recipes/99", map[string]any{}); code != 404 {
		t.Errorf("an unknown recipe = %d, want 404", code)
	}
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", carbonara)
	path := fmt.Sprintf("/api/recipes/%d", recipe.ID)
	call[any](t, k, http.MethodPatch, path, map[string]any{"is_favorite": true, "is_planned": true})
	call[any](t, k, http.MethodPatch, path, map[string]any{})
	if got := k.saved(t, recipe.ID); !got.IsFavorite || !got.IsPlanned {
		t.Errorf("recipe = %+v, want both", got.RecipeSummary)
	}
}
