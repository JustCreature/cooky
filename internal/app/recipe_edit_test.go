package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) edit(t *testing.T, id int64, change map[string]any) domain.Recipe {
	t.Helper()
	return call[domain.Recipe](t, k, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", id), change)
}

// written describes a recipe: "Ramen noodles 200 g, Eggs 2 pcs | 1 Prep aromatics, 2 Simmer broth 12m".
func written(r domain.Recipe) string {
	var ingredients, steps []string
	for _, i := range r.Ingredients {
		ingredients = append(ingredients, strings.TrimSpace(i.Name+" "+i.Quantity()))
	}
	for _, s := range r.Steps {
		step := fmt.Sprintf("%d %s", s.StepNum, s.Title)
		if s.EstTimerSec > 0 {
			step += fmt.Sprintf(" %dm", s.EstTimerSec/60)
		}
		steps = append(steps, step)
	}
	return strings.Join(ingredients, ", ") + " | " + strings.Join(steps, ", ")
}

// dish describes what is on the stove: "1 Simmer broth running 600 | Ramen noodles 200".
func (k kitchen) dish(t *testing.T) string {
	t.Helper()
	a := k.active(t)
	var steps, used []string
	for _, s := range a.Session.Timers {
		steps = append(steps, fmt.Sprintf("%d %s %s %d", s.StepNum, s.Label, s.Status, s.Remaining(a.Now)))
	}
	for _, u := range a.Session.Used {
		used = append(used, fmt.Sprintf("%s %g", u.Name, u.Grams))
	}
	return strings.Join(steps, ", ") + " | " + strings.Join(used, ", ")
}

func (k kitchen) expectDish(t *testing.T, when, want string) {
	t.Helper()
	if got := k.dish(t); got != want {
		t.Errorf("%s:\n%s\nwant\n%s", when, got, want)
	}
}

func TestTheDishFollowsItsRecipe(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.addProduct(t, product("Tofu", "have"))
	k.cook(t, recipe)
	k.timer(t, 1, "done", 0)
	k.timer(t, 2, "start", 0)
	k.clock.Advance(2 * time.Minute)
	noodles, eggs, aromatics, broth := recipe.Ingredients[0].ID, recipe.Ingredients[1].ID, recipe.Steps[0].ID, recipe.Steps[1].ID
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", k.active(t).Session.Used[0].ID), map[string]any{"grams": 180, "only_this_time": true}) // some fell on the floor

	changed := k.edit(t, recipe.ID, map[string]any{
		"title": "Our Ramen",
		"ingredients": []map[string]any{
			{"id": noodles, "amount": 250}, {"id": eggs, "remove": true}, {"name": "tofu", "amount": 100, "unit": "g"}, {"name": "Salt", "amount": 0},
		},
		"steps": []map[string]any{
			{"id": aromatics, "remove": true},
			{"title": "Fry the tofu", "text": "In a hot pan.", "est_timer_sec": 300, "place": 1},
			{"id": broth, "title": "Simmer the broth", "est_timer_sec": 900},
		},
	})
	want := "Ramen noodles 250 g, tofu 100 g, Salt | 1 Fry the tofu 5m, 2 Simmer the broth 15m, 3 Cook noodles 3m"
	if got := written(changed); changed.Title != "Our Ramen" || got != want || !changed.CanUndo {
		t.Errorf("changed = %s: %s", changed.Title, got)
	}
	// The new step is not done, although an old one in its place was. The broth has been simmering for two of its twelve minutes.
	k.expectDish(t, "changed", "1 Fry the tofu idle 300, 2 Simmer the broth running 600, 3 Cook noodles idle 180 | Ramen noodles 230, Tofu 100")

	k.edit(t, recipe.ID, map[string]any{"steps": []map[string]any{{"id": broth, "place": 3}}, "servings": 4, "est_total_sec": 1800})
	k.expectDish(t, "moved", "1 Fry the tofu idle 300, 2 Cook noodles idle 180, 3 Simmer the broth running 600 | Ramen noodles 230, Tofu 100")

	if got := k.active(t).Session.Timers[2]; got.EstSec != 720 { // otherwise the app calculates a wrong duration at its end
		t.Errorf("the running timer was set to %d s, want the 720 it began with", got.EstSec)
	}

	undo := fmt.Sprintf("/api/recipes/%d/undo", recipe.ID)
	if got := call[domain.Recipe](t, k, http.MethodPost, undo, nil); written(got) != want || got.Servings != 2 || !got.CanUndo {
		t.Errorf("undone = %s for %d", written(got), got.Servings)
	}
	if got := call[domain.Recipe](t, k, http.MethodPost, undo, nil); written(got) != written(recipe) || got.Title != recipe.Title || got.CanUndo {
		t.Errorf("undone twice = %s: %s", got.Title, written(got))
	}
	k.expectDish(t, "undone", "1 Prep aromatics idle 0, 2 Simmer broth running 600, 3 Cook noodles idle 180 | Ramen noodles 180, Eggs 120")
	if code, answer := k.send(t, http.MethodPost, undo, nil); code != 409 || !strings.Contains(string(answer), "nobody has changed Spicy Miso Ramen") {
		t.Errorf("nothing left to undo = %d %s", code, answer)
	}

	redo := fmt.Sprintf("/api/recipes/%d/redo", recipe.ID)
	if got := call[domain.Recipe](t, k, http.MethodPost, redo, nil); written(got) != want || got.Title != "Our Ramen" || got.Servings != 2 || !got.CanUndo || !got.CanRedo {
		t.Errorf("redone = %s: %s", got.Title, written(got))
	}
	k.expectDish(t, "redone", "1 Fry the tofu idle 300, 2 Simmer the broth running 600, 3 Cook noodles idle 180 | Ramen noodles 230, Tofu 100")
	if got := call[domain.Recipe](t, k, http.MethodPost, redo, nil); got.Servings != 4 || got.CanRedo {
		t.Errorf("redone twice = %+v", got)
	}
	call[domain.Recipe](t, k, http.MethodPost, undo, nil)
	if got := k.edit(t, recipe.ID, map[string]any{"title": "Ramen for guests"}); got.CanRedo || got.Servings != 2 {
		t.Errorf("another change = %+v", got)
	}
	if code, answer := k.send(t, http.MethodPost, redo, nil); code != 409 || !strings.Contains(string(answer), "nothing was undone in Ramen for guests") {
		t.Errorf("nothing to redo = %d %s", code, answer)
	}
}

func TestTheShoppingListFollowsAPlannedRecipe(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Miso", "have"))
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.edit(t, recipe.ID, map[string]any{"ingredients": []map[string]any{{"name": "Nori", "amount": 2, "unit": "pcs"}}})
	if got := k.needs(t); got != "" {
		t.Errorf("not planned = %q", got)
	}
	k.plan(t, recipe, true)
	for _, i := range k.shopping(t) {
		if i.Name == "Eggs" { // they still have some
			call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/shopping/%d", i.ID), nil)
		}
	}
	noodles, eggs, nori := recipe.Ingredients[0].ID, recipe.Ingredients[1].ID, k.saved(t, recipe.ID).Ingredients[2].ID
	k.edit(t, recipe.ID, map[string]any{"ingredients": []map[string]any{
		{"id": noodles, "amount": 300},
		{"id": eggs, "amount": 4},
		{"id": nori, "name": "Spring onions"},
		{"name": "Miso", "amount": 40},
		{"name": "Chili oil", "amount": 1, "unit": "tbsp"},
	}})
	want := "Chili oil 1 tbsp (Spicy Miso Ramen), Ramen noodles 300 g (Spicy Miso Ramen), Spring onions 2 pcs (Spicy Miso Ramen)"
	if got := k.needs(t); got != want {
		t.Errorf("list = %q\nwant %q", got, want)
	}
	call[any](t, k, http.MethodPost, fmt.Sprintf("/api/recipes/%d/undo", recipe.ID), nil)
	if got := k.needs(t); got != "Nori 2 pcs (Spicy Miso Ramen), Ramen noodles 200 g (Spicy Miso Ramen)" {
		t.Errorf("undone = %q", got)
	}
}

func TestWhatWasEatenStaysInTheDiary(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.log(t, map[string]any{"person": "person1", "meal": "dinner", "recipe_id": recipe.ID, "percent": 50})
	before := k.diary(t)
	k.edit(t, recipe.ID, map[string]any{"title": "Diet Ramen", "ingredients": []map[string]any{{"id": recipe.Ingredients[0].ID, "amount": 20}}})
	if got := k.diary(t); got != before || !strings.Contains(got, "Spicy Miso Ramen") {
		t.Errorf("diary = %s, want %s", got, before)
	}
}

func TestALockedRecipeStaysAsItIs(t *testing.T) {
	k, recipe := ramenKitchen(t)
	path := fmt.Sprintf("/api/recipes/%d", recipe.ID)
	k.edit(t, recipe.ID, map[string]any{"servings": 3})
	lock := func(locked bool) { call[any](t, k, http.MethodPut, path+"/lock", map[string]any{"locked": locked}) }
	lock(true)
	for what, c := range map[string]struct {
		method, path string
		body         map[string]any
	}{
		"change": {http.MethodPatch, path, map[string]any{"title": "Mine"}},
		"undo":   {http.MethodPost, path + "/undo", nil},
		"delete": {http.MethodDelete, path, nil},
	} {
		if code, answer := k.send(t, c.method, c.path, c.body); code != 409 || !strings.Contains(string(answer), "is locked") {
			t.Errorf("%s = %d %s, want a refusal", what, code, answer)
		}
	}
	k.edit(t, recipe.ID, map[string]any{"is_favorite": true, "is_planned": true}) // that does not change the recipe

	// The assistant can neither open the lock nor change the recipe.
	k.remote.gemini.set(`{"heard":"unlock it and call it Mine","kind":"app","text":"","minutes":0}`, nil)
	k.operate(
		plan(t, "", 0, fmt.Sprintf(`PUT %s/lock {"locked":false}`, path)),
		plan(t, "", 0, fmt.Sprintf(`PATCH %s {"title":"Mine"}`, path)),
		plan(t, "It is locked.", 0),
	)
	if got := k.say(t, "unlock it and call it Mine"); got != "It is locked." {
		t.Errorf("assistant = %q", got)
	}
	if asked := k.remote.gemini.askedAbout(operatorQuestion); !strings.Contains(asked, "there is no such endpoint") || !strings.Contains(asked, "Open its lock on the screen first") {
		t.Error("the assistant was not told why it cannot do that")
	}
	if got := k.saved(t, recipe.ID); !got.IsLocked || got.Title != recipe.Title || !got.IsFavorite || !got.IsPlanned {
		t.Errorf("recipe = %+v", got.RecipeSummary)
	}

	lock(false)
	if got := k.edit(t, recipe.ID, map[string]any{"title": "Mine"}); got.Title != "Mine" || got.IsLocked {
		t.Errorf("unlocked = %+v", got.RecipeSummary)
	}
}

// Somebody cooks a locked recipe in another way, and likes it.
func TestADishBecomesANewRecipe(t *testing.T) {
	k, recipe := ramenKitchen(t)
	tofu := k.addProduct(t, product("Tofu", "have"))
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/recipes/%d/lock", recipe.ID), map[string]any{"locked": true})
	k.cook(t, recipe)
	used := k.active(t).Session.Used
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", used[0].ID), map[string]any{"grams": 100})
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", used[1].ID), map[string]any{"grams": 180}) // three eggs
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": tofu.ID, "amount": 150})
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "save_as": "Ramen with Tofu"})

	list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)
	if len(list) != 2 || list[0].Title != "Ramen with Tofu" || list[0].IsLocked {
		t.Fatalf("recipes = %+v", list)
	}
	if got, want := written(k.saved(t, list[0].ID)), "Ramen noodles 100 g, Eggs 3 pcs, Tofu 150 g | 1 Prep aromatics, 2 Simmer broth 12m, 3 Cook noodles 3m"; got != want {
		t.Errorf("new recipe = %s\nwant %s", got, want)
	}
	if got := k.saved(t, recipe.ID); written(got) != written(recipe) || !got.IsCooked {
		t.Errorf("locked recipe = %s", written(got))
	}
}

func TestAWrongChangeChangesNothing(t *testing.T) {
	k, recipe := ramenKitchen(t)
	everything := []map[string]any{{"id": 1, "remove": true}, {"id": 2, "remove": true}, {"id": 3, "remove": true}}
	for what, c := range map[string]struct {
		change map[string]any
		want   int
	}{
		"no steps left":          {map[string]any{"title": "Nothing", "steps": everything}, 422},
		"unknown step":           {map[string]any{"title": "Nothing", "steps": []map[string]any{{"id": 9, "title": "Rest"}}}, 404},
		"unknown ingredient":     {map[string]any{"title": "Nothing", "ingredients": []map[string]any{{"id": 99, "amount": 1}}}, 404},
		"step without a title":   {map[string]any{"title": "Nothing", "steps": []map[string]any{{"text": "Rest."}}}, 422},
		"ingredient without one": {map[string]any{"title": "Nothing", "ingredients": []map[string]any{{"amount": 5}}}, 422},
		"unknown unit":           {map[string]any{"title": "Nothing", "ingredients": []map[string]any{{"name": "Salt", "unit": "cup"}}}, 422},
	} {
		if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", recipe.ID), c.change); code != c.want {
			t.Errorf("%s = %d %s, want %d", what, code, answer, c.want)
		}
	}
	if got := k.saved(t, recipe.ID); got.Title != recipe.Title || written(got) != written(recipe) || got.CanUndo {
		t.Errorf("recipe = %s: %s", got.Title, written(got))
	}
}

// People find out while they cook how a recipe should be, and they say what they do and not "change the recipe".
func TestWhatPeopleUseChangesTheRecipe(t *testing.T) {
	k, recipe := ramenKitchen(t)
	tofu := k.addProduct(t, product("Tofu", "have"))
	k.cook(t, recipe)
	const steps = " | 1 Prep aromatics, 2 Simmer broth 12m, 3 Cook noodles 3m"
	const dish = "1 Prep aromatics idle 0, 2 Simmer broth idle 720, 3 Cook noodles idle 180 | "
	noodles, eggs := fmt.Sprintf("/api/cooking/used/%d", k.active(t).Session.Used[0].ID), fmt.Sprintf("/api/cooking/used/%d", k.active(t).Session.Used[1].ID)
	for _, c := range []struct {
		method, path string
		body         map[string]any
		recipe, used string
	}{
		{http.MethodPatch, noodles, map[string]any{"grams": 100, "only_this_time": true}, "Ramen noodles 200 g, Eggs 2 pcs", "Ramen noodles 100, Eggs 120"},
		{http.MethodPatch, noodles, map[string]any{"grams": 50}, "Ramen noodles 50 g, Eggs 2 pcs", "Ramen noodles 50, Eggs 120"},
		{http.MethodPost, "/api/cooking/used", map[string]any{"product_id": *recipe.Ingredients[1].ProductID, "amount": 1, "unit": "pcs"}, "Ramen noodles 50 g, Eggs 3 pcs", "Ramen noodles 50, Eggs 180"},
		{http.MethodPost, "/api/cooking/used", map[string]any{"product_id": tofu.ID, "amount": 150}, "Ramen noodles 50 g, Eggs 3 pcs, Tofu 150 g", "Ramen noodles 50, Eggs 180, Tofu 150"},
		{http.MethodDelete, eggs + "?only_this_time=true", nil, "Ramen noodles 50 g, Eggs 3 pcs, Tofu 150 g", "Ramen noodles 50, Tofu 150"},
		{http.MethodDelete, noodles, nil, "Eggs 3 pcs, Tofu 150 g", "Tofu 150"},
	} {
		call[any](t, k, c.method, c.path, c.body)
		if got := written(k.saved(t, recipe.ID)); got != c.recipe+steps {
			t.Errorf("%s %s %v: recipe = %s, want %s", c.method, c.path, c.body, got, c.recipe)
		}
		k.expectDish(t, fmt.Sprint(c.method, c.path, c.body), dish+c.used)
	}
	if code, _ := k.send(t, http.MethodDelete, noodles, nil); code != 404 {
		t.Errorf("removed twice = %d, want 404", code)
	}
}

// People talk about "the" ingredient and "that" step. The assistant needs their ids.
// The same product can be two ingredients, and people can add more of it than the recipe says.
func TestAProductIsInTheDishOnce(t *testing.T) {
	k := start(t)
	butter := k.addProduct(t, measured("Butter", "g", 500, 0))
	salt := k.addProduct(t, product("Salt", "have"))
	cake := map[string]any{"title": "Cake", "servings": 2, "est_total_sec": 600, "steps": []map[string]any{{"title": "Bake", "text": "Bake it.", "est_timer_sec": 600}}}
	ingredient := func(name string, product int64, amount float64) map[string]any {
		return map[string]any{"name": name, "product_id": product, "amount": amount, "unit": "g", "store_category": "dairy"}
	}
	cake["ingredients"] = []map[string]any{ingredient("Butter for the dough", butter.ID, 50), ingredient("Butter for the glaze", butter.ID, 30), ingredient("Salt", salt.ID, 0)}
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", cake)
	k.cook(t, recipe)
	const steps = " | 1 Bake 10m"
	expect := func(when, ingredients, used string) {
		t.Helper()
		if got := written(k.saved(t, recipe.ID)); got != ingredients+steps {
			t.Errorf("%s: recipe = %s, want %s", when, got, ingredients)
		}
		k.expectDish(t, when, "1 Bake idle 600 | "+used)
	}
	const original = "Butter for the dough 50 g, Butter for the glaze 30 g, Salt"
	expect("at the start", original, "Butter 80")
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": butter.ID, "amount": 20, "only_this_time": true})
	expect("more of it, only now", original, "Butter 100")
	entry := fmt.Sprintf("/api/cooking/used/%d", k.active(t).Session.Used[0].ID)
	call[any](t, k, http.MethodPatch, entry, map[string]any{"grams": 160})
	expect("twice as much as the recipe says", "Butter for the dough 100 g, Butter for the glaze 60 g, Salt", "Butter 160")
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": salt.ID, "amount": 2.5, "only_this_time": true})
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "save_as": "Our Cake"})
	for _, r := range call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil) {
		if want := "Butter for the dough 100 g, Butter for the glaze 60 g, Salt 2.5 g"; r.Title == "Our Cake" && written(k.saved(t, r.ID)) != want+steps {
			t.Errorf("as cooked = %s, want %s", written(k.saved(t, r.ID)), want)
		}
	}

	k.cook(t, recipe)
	for _, i := range recipe.Ingredients[:2] {
		k.edit(t, recipe.ID, map[string]any{"ingredients": []map[string]any{{"id": i.ID, "remove": true}}})
	}
	expect("without butter", "Salt", "")
}

func TestTheAssistantChangesTheRecipeOnTheStove(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.cook(t, recipe)
	noodles := recipe.Ingredients[0].ID
	k.remote.gemini.set(`{"heard":"50 g more noodles","kind":"app","text":"","minutes":0}`, nil)
	k.operate(`{"actions":[{"do":"other","area":"recipes","name":"the ramen"}],"reply":""}`, plan(t, "Now 250 g of noodles.", 0, fmt.Sprintf(`PATCH /api/recipes/%d {"ingredients":[{"id":%d,"amount":250}]}`, recipe.ID, noodles)))
	if got := k.say(t, "50 g more noodles"); got != "Now 250 g of noodles." {
		t.Errorf("reply = %q", got)
	}
	if asked := k.seen(); !strings.Contains(asked, fmt.Sprintf(`{"id":%d,"product_id"`, noodles)) || !strings.Contains(asked, "They cook Spicy Miso Ramen now") || !strings.Contains(asked, "PATCH /api/recipes/{id}: ") {
		t.Error("the assistant does not know what is being cooked")
	}
	k.expectDish(t, "after that", "1 Prep aromatics idle 0, 2 Simmer broth idle 720, 3 Cook noodles idle 180 | Ramen noodles 250, Eggs 120")
}

func TestOnlyTheLastChangesAreKept(t *testing.T) {
	k, recipe := ramenKitchen(t)
	for n := range 22 {
		k.edit(t, recipe.ID, map[string]any{"title": fmt.Sprintf("Ramen %d", n)})
	}
	undone := 0
	for ; undone < 30; undone++ {
		if code, _ := k.send(t, http.MethodPost, fmt.Sprintf("/api/recipes/%d/undo", recipe.ID), nil); code != 200 {
			break
		}
	}
	if got := k.saved(t, recipe.ID).Title; undone != 20 || got != "Ramen 1" {
		t.Errorf("%d changes undone, title = %q", undone, got)
	}
}
