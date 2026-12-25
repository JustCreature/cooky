package app_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// ramenKitchen has eggs of 60 g with 150 kcal / 100 g and noodles with 350 kcal / 100 g.
func ramenKitchen(t *testing.T) (kitchen, domain.Recipe) {
	t.Helper()
	k := start(t)
	eggs, noodles := product("Eggs", "have"), product("Ramen noodles", "low")
	eggs["default_unit"], eggs["grams_per_piece"], eggs["kcal_100g"] = "pcs", 60, 150
	noodles["kcal_100g"] = 350
	k.addProduct(t, eggs)
	k.addProduct(t, noodles)
	return k, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
}

func TestFinishAndLogTheMeal(t *testing.T) {
	k, recipe := ramenKitchen(t)
	tofu := k.addProduct(t, product("Tofu", "have")) // 144 kcal
	k.cook(t, recipe)
	used := k.active(t).Session.Used
	if len(used) != 2 || used[0].Name != "Ramen noodles" || used[0].Grams != 200 || used[1].Grams != 120 || used[1].Kcal != 180 {
		t.Fatalf("suggested products = %+v", used)
	}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", used[0].ID), map[string]any{"grams": 100}) // 350 kcal
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/cooking/used/%d", used[1].ID), nil)
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": tofu.ID, "amount": 100})
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{
		"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "me_percent": 55},
	})
	want := "me dinner Spicy Miso Ramen 55% 272\nwife dinner Spicy Miso Ramen 45% 222"
	if got := k.diary(t); got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", used[0].ID), map[string]any{"grams": 1}); code != 404 {
		t.Errorf("changing a finished session = %d, want 404", code)
	}
}

func TestMealIsNotLoggedByAccident(t *testing.T) {
	k, recipe := ramenKitchen(t)
	meal := map[string]any{"date": today, "meal": "dinner", "me_percent": 100}
	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "abandoned", "meal": meal})
	if got := k.diary(t); got != "" {
		t.Errorf("abandoned dish was logged: %s", got)
	}

	k.cook(t, recipe)
	for _, u := range k.active(t).Session.Used {
		call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/cooking/used/%d", u.ID), nil)
	}
	finish := map[string]any{"outcome": "completed", "meal": meal}
	if code, body := k.send(t, http.MethodPost, "/api/cooking/finish", finish); code != 422 || k.active(t).Session == nil {
		t.Errorf("logging nothing = %d %s; the session must stay open", code, body)
	}
}

func TestWhatCanWeCook(t *testing.T) {
	k, recipe := ramenKitchen(t) // 25 minutes, but the noodles are low
	fromFridge := func() bool {
		return call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)[0].FromFridge
	}
	if fromFridge() {
		t.Error("the noodles are low, so this should not count as cookable")
	}
	id := *recipe.Ingredients[0].ProductID
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", id), map[string]any{"stock_status": "have"})
	if !fromFridge() {
		t.Error("everything is at home")
	}

	k.runJobs(t)
	k.remote.gemini.set(`{"kind":"ideas","text":"","max_minutes":30,"from_fridge":true}`, nil)
	k.remote.telegram.receive(partnerA, "what can we cook in half an hour with what we have?")
	k.waitForMessage(t, "You could cook:\n• Spicy Miso Ramen, 25 min (everything is at home)")
	k.remote.gemini.set(`{"kind":"ideas","text":"","max_minutes":20,"from_fridge":false}`, nil)
	k.remote.telegram.receive(partnerA, "under 20 min?")
	k.waitForMessage(t, "None of our recipes fits")
}
