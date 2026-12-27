package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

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
		"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 55},
	})
	want := "person1 dinner Spicy Miso Ramen 55% 272\nperson2 dinner Spicy Miso Ramen 45% 222"
	if got := k.diary(t); got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", used[0].ID), map[string]any{"grams": 1}); code != 404 {
		t.Errorf("changing a finished session = %d, want 404", code)
	}
}

func TestMealIsNotLoggedByAccident(t *testing.T) {
	k, recipe := ramenKitchen(t)
	meal := map[string]any{"date": today, "meal": "dinner", "person1_percent": 100}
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

func TestNutritionEnteredWhileCooking(t *testing.T) {
	k := start(t)
	bought := product("Ramen noodles", "have")
	bought["source"] = "shopping" // nobody has entered its nutrition yet
	bought["kcal_100g"], bought["protein_100g"], bought["fat_100g"], bought["carbs_100g"] = 0, 0, 0, 0
	noodles := k.addProduct(t, bought)
	path := fmt.Sprintf("/api/fridge/products/%d", noodles.ID)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.cook(t, recipe)
	used := k.active(t).Session.Used
	if len(used) != 1 || used[0].Grams != 200 || used[0].Kcal != 0 {
		t.Fatalf("used = %+v", used)
	}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", used[0].ID), map[string]any{"grams": 250})

	feed, stop := k.hub.Subscribe()
	defer stop()
	call[any](t, k, http.MethodPut, path, product("Ramen noodles", "have")) // 144 kcal, P 15
	if used = k.active(t).Session.Used; used[0].Grams != 250 || used[0].Kcal != 360 || used[0].Protein != 37.5 {
		t.Errorf("used after entering the nutrition = %+v", used)
	}
	var topics []string
	for len(topics) < 2 {
		select {
		case event := <-feed:
			topics = append(topics, event.Type)
		case <-time.After(time.Second):
			t.Fatalf("published %v, want fridge and cooking", topics)
		}
	}
	if !slices.Contains(topics, "cooking") {
		t.Errorf("published %v, the screens do not reload the dish", topics)
	}

	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{
		"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 100},
	})
	other := product("Ramen noodles", "have")
	other["kcal_100g"] = 350
	call[any](t, k, http.MethodPut, path, other)
	if got := k.diary(t); got != "person1 dinner Spicy Miso Ramen 100% 360" {
		t.Errorf("the diary changed later: %s", got)
	}
	var kcal float64
	if err := k.conn.QueryRowContext(t.Context(), "SELECT sum(kcal) FROM session_ingredients").Scan(&kcal); err != nil || kcal != 360 {
		t.Errorf("the finished session has %v kcal (%v), want 360", kcal, err)
	}
}

func TestUsedAmountIsMoreThanNothing(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.cook(t, recipe)
	path := fmt.Sprintf("/api/cooking/used/%d", k.active(t).Session.Used[0].ID)
	if code, body := k.send(t, http.MethodPatch, path, map[string]any{"grams": 0}); code != 422 {
		t.Errorf("0 g = %d %s, want 422", code, body)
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

	call[any](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Pancakes", "servings": 2, "est_total_sec": 0, "ingredients": []any{},
		"steps": []map[string]any{{"title": "Bake", "text": "Bake until golden.", "est_timer_sec": 0}},
	})
	k.remote.gemini.set(`{"kind":"ideas","text":"","max_minutes":0,"from_fridge":false}`, nil)
	k.remote.telegram.receive(partnerA, "any ideas?")
	k.waitForMessage(t, "You could cook:\n• Pancakes\n• Spicy Miso Ramen, 25 min")
}
