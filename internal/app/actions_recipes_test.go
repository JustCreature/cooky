package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

func items(all ...string) []map[string]any {
	var list []map[string]any
	for _, item := range all {
		name, amount, _ := strings.Cut(item, ": ")
		list = append(list, map[string]any{"name": name, "amount": amount})
	}
	return list
}

func TestRecipesByAction(t *testing.T) {
	k := atHome(t)
	change := func(more ...any) map[string]any {
		body := map[string]any{"recipe": "egg and chips"}
		for i := 0; i+1 < len(more); i += 2 {
			body[more[i].(string)] = more[i+1]
		}
		return body
	}
	fry := []map[string]any{{"title": "Fry", "text": "Fry the chips.", "minutes": 12.5}}
	k.steps(t, []step{
		{"save_recipe", map[string]any{"title": "egg and chips"}, "? What goes into egg and chips?"},
		{"save_recipe", map[string]any{"title": "egg and chips", "ingredients": items("french fries: 300 g")}, "422"}, // it needs steps
		{"save_recipe", map[string]any{"title": "Cake with cream", "ingredients": items("cake: 100 g"), "steps": fry}, "? Which one do you mean: Marmorkuchen or Zitronenkuchen?"},
		{"save_recipe", map[string]any{"title": "egg and chips", "ingredients": items("french fries: 300 g", "Eier: 2", "Butter: 1 tbsp", "Salt"), "steps": fry}, "The recipe Egg and chips is saved, with 300 g French fries, 2 pcs Eier, 1 tbsp Butter, Salt. All of it has 605 kcal. That is without Butter, because nobody knows the calories."},
		{"save_recipe", map[string]any{"title": "Egg and Chips", "ingredients": items("Eier: 2"), "steps": fry}, "409"}, // a second one is no change
		{"change_recipe", change("ingredients", items("fries: 250 g")), "Changed in Egg and chips: 250 g French fries, instead of 300 g. All of it has 533 kcal. That is without Butter, because nobody knows the calories."},
		{"change_recipe", change("ingredients", items("fries: +50 g", "Eier: +60 g", "Milk: 100 ml"), "remove", []string{"salt"}), "Changed in Egg and chips: 300 g French fries, instead of 250 g, 3 pcs Eier, instead of 2 pcs, 100 ml Milk is new, without Salt. All of it has 691 kcal. That is without Butter and Milk, because nobody knows the calories."},
		{"change_recipe", change("undo", true), "The last change of Egg and chips is taken back. All of it has 533 kcal. That is without Butter, because nobody knows the calories."},
		{"change_recipe", change("redo", true), "The change of Egg and chips is there again. All of it has 691 kcal. That is without Butter and Milk, because nobody knows the calories."},
		{"change_recipe", change("ingredients", items("fries: half")), "Changed in Egg and chips: 150 g French fries, instead of 300 g. All of it has 475 kcal. That is without Butter and Milk, because nobody knows the calories."},
		{"change_recipe", change("remove", []string{"cheddar"}), "404"},
		{"change_recipe", change("ingredients", items("cheddar: +20 g")), "404"}, // more of nothing
		{"change_recipe", change("ingredients", items("Fala((fel: +20 g")), "Changed in Egg and chips: 20 g Falafel is new. All of it has 504 kcal. That is without Butter and Milk, because nobody knows the calories."},
		{"change_recipe", change("remove", []string{"falafel"}), "Changed in Egg and chips: without Falafel. All of it has 475 kcal. That is without Butter and Milk, because nobody knows the calories."},
		{"change_recipe", change(), "422"},
		{"change_recipe", change("title", "Friday Chips", "servings", 3, "steps", []map[string]any{{"step": 1, "minutes": 15}, {"title": "Serve", "text": "Eat."}}), "Changed in Egg and chips: the title is Friday Chips now, 3 servings, step 1 is different, the step Serve is new."},
		{"change_recipe", map[string]any{"recipe": "friday chips", "steps": []map[string]any{{"title": "2", "remove": true}}}, "422"}, // which one?
		{"change_recipe", map[string]any{"recipe": "friday chips", "plan": true}, "Friday Chips is planned. On the shopping list: 1 tbsp Butter, 100 ml Milk."},
		{"change_recipe", map[string]any{"recipe": "friday chips", "plan": false, "favorite": true}, "Friday Chips is not planned any more. Friday Chips is a favourite now."},
		{"change_recipe", map[string]any{"recipe": "goulash", "plan": true}, "404"},
	})
	id := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)[0].ID
	if r := k.saved(t, id); written(r) != "French fries 150 g, Eier 3 pcs, Butter 1 tbsp, Milk 100 ml | 1 Fry 15m, 2 Serve" || *r.Ingredients[1].ProductID != k.known(t, "Eier Größe M").ID {
		t.Errorf("recipe = %s", written(r))
	}
	if left := k.shopping(t); len(left) != 0 {
		t.Errorf("shopping list = %+v after it was planned no more", left)
	}
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/recipes/%d/lock", id), map[string]any{"locked": true})
	k.steps(t, []step{
		{"change_recipe", map[string]any{"recipe": "chips", "ingredients": items("Butter: 50 g")}, "! Friday Chips is locked, so nothing has changed. Only you can open its lock, on the screen."},
		{"change_recipe", map[string]any{"recipe": "chips", "plan": true}, "Friday Chips is planned. On the shopping list: 1 tbsp Butter, 100 ml Milk."},
	})
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/recipes/%d/lock", id), map[string]any{"locked": false})
	k.steps(t, []step{
		{"change_recipe", map[string]any{"recipe": "chips", "delete": true}, "? The recipe Friday Chips would be gone. Shall I really delete it?"},
		{"change_recipe", map[string]any{"recipe": "chips", "delete": true, "confirmed": fmt.Sprintf("delete recipe %d", id)}, "Deleted: Friday Chips."},
	})
}

func TestInventingARecipe(t *testing.T) {
	k := atHome(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	got := k.act(t, "save_recipe", map[string]any{"title": "Ramen", "invent": "something spicy with noodles", "plan": true})
	if !strings.HasPrefix(got, "The recipe Spicy Miso Ramen is saved, with 200 g Ramen noodles, 2 pcs Eggs.") || !strings.Contains(got, "is planned. On the shopping list: 200 g Ramen noodles") {
		t.Errorf("answer = %s", got)
	}
}

func TestCookingByAction(t *testing.T) {
	k, recipe := ramenKitchen(t)
	k.names(t)
	k.steps(t, []step{
		{"cook", map[string]any{"what": "finish"}, "409"},
		{"cook", map[string]any{"what": "start", "recipe": "ramen"}, "Let us cook Spicy Miso Ramen. Step 1: Prep aromatics. Mince garlic and ginger."},
		{"cook", map[string]any{"what": "next"}, "Step 2: Simmer broth. Add stock and miso."},
		{"cook", map[string]any{"what": "used", "food": "noodles", "amount": "+50 g"}, "This time Spicy Miso Ramen is with 250 g of Ramen noodles. The recipe stays as it is."},
		{"cook", map[string]any{"what": "used", "food": "eggs", "amount": "0"}, "This time Spicy Miso Ramen is without Eggs. The recipe stays as it is."},
		{"cook", map[string]any{"what": "used", "food": "caviar", "amount": "50 g"}, "404"},
		{"cook", map[string]any{"what": "finish", "meal": "dinner", "person1": "50%"}, "? What part of all of Spicy Miso Ramen did Kim have, in percent?"},
		{"cook", map[string]any{"what": "abandon"}, "? The timers of Spicy Miso Ramen and what you have used would be gone. Shall I really stop it?"},
	})
	k.expectDish(t, "after that", "1 Prep aromatics done 0, 2 Simmer broth idle 720, 3 Cook noodles idle 180 | Ramen noodles 250")
	got := k.act(t, "cook", map[string]any{"what": "finish", "meal": "dinner", "person1": "half", "person2": "30%"}) // the rest is in the fridge
	if !strings.HasPrefix(got, "Spicy Miso Ramen is finished. Logged for dinner: Spicy Miso Ramen, 50% for Alex, ") || !strings.Contains(got, "and 30% for Kim, ") {
		t.Errorf("answer = %s", got)
	}
	if diary := k.diary(t); !strings.HasPrefix(diary, "person1 dinner Spicy Miso Ramen 50%") || !strings.Contains(diary, "person2 dinner Spicy Miso Ramen 30%") {
		t.Errorf("diary = %s", diary)
	}
	if saved := k.saved(t, recipe.ID); saved.Ingredients[0].Amount != 200 {
		t.Errorf("the recipe has changed: %+v", saved.Ingredients)
	}
}

// Half for each of them is what the dish says by itself, and then nobody heard that its calories are not all of them.
func TestHalfForEachIsNotAllOfTheCalories(t *testing.T) {
	k := atHome(t)
	cook := func(person1, person2 string) string {
		t.Helper()
		k.act(t, "cook", map[string]any{"what": "start", "recipe": "chips"})
		return k.act(t, "cook", map[string]any{"what": "finish", "meal": "dinner", "person1": person1, "person2": person2})
	}
	k.act(t, "save_recipe", map[string]any{"title": "Chips", "ingredients": items("french fries: 100 g", "Butter: 1 tbsp"), "steps": []map[string]any{{"title": "Fry", "text": "Fry."}}})
	if got, want := cook("50%", "50%"), "Chips is finished. Logged for dinner: Chips, 50% each for Alex and Kim, 72 kcal each. That is without Butter, because nobody knows the calories."; got != want {
		t.Errorf("answer = %s\nwant %s", got, want)
	}
	// The second pan has nothing to do with the first one.
	if got, want := cook("60%", "30%"), "Chips is finished. Logged for dinner: Chips, 60% for Alex, 86 kcal, and 30% for Kim, 43 kcal. That is without Butter, because nobody knows the calories."; got != want {
		t.Errorf("answer = %s\nwant %s", got, want)
	}
	if got, want := k.diary(t), "person1 dinner Chips 50% 72\nperson2 dinner Chips 50% 72\nperson1 dinner Chips 60% 86\nperson2 dinner Chips 30% 43"; got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
}

func TestImprovisingByAction(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.steps(t, []step{
		{"improvise", map[string]any{"what": "note", "text": "nothing"}, "404"},
		{"improvise", map[string]any{"what": "start", "name": "Falafel plate"}, "Tell me what you do and add, and I write it down."},
	})
	id := call[[]domain.ImprovisationSummary](t, k, http.MethodGet, improvisations, nil)[0].ID
	k.notes(t, id, "Alex fries 200 g of falafel, with fries", "", fmt.Sprintf("0 %d Falafel add 200 g 200 g; 0 %d Fries add 0 g", k.known(t, "Falafel").ID, k.known(t, "Pommes frites").ID))
	k.steps(t, []step{
		{"improvise", map[string]any{"what": "finish"}, "Falafel plate is paused, and you can always go on with it." +
			"Nobody has said this yet. Ask for it in one sentence, except for spices and water, and note the answers: How much is in it of Pommes frites? Who has eaten how much of it? It is in nobody's diary yet."},
		{"improvise", map[string]any{"what": "eaten", "name": "falafel plate", "meal": "dinner", "person1": "60%", "person2": "rest"}, "Logged for dinner: Falafel plate, 60% for Alex, 173 kcal, and 40% for Kim, 115 kcal." +
			"Nobody has said this yet. Ask for it in one sentence, except for spices and water, and note the answers: How much is in it of Pommes frites?"},
		{"improvise", map[string]any{"what": "note", "name": "the falafel plate", "text": "nothing more"}, "Noted for Falafel plate."},
		{"improvise", map[string]any{"what": "split", "name": "falafel", "part": []string{"french fries"}, "title": "Chips"}, "Chips is a dish of its own now, next to Falafel plate."},
		{"improvise", map[string]any{"what": "merge", "name": "falafel plate", "other": "chips"}, "Falafel plate is one dish now, with everything of Chips."},
		{"improvise", map[string]any{"what": "continue"}, "You go on with Falafel plate."},
	})
}

// Sorted by its words alone, "200 g of falafel" was something that they had bought.
func TestTheChatKnowsThatSomebodyCooks(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	sorted := func() bool { return k.remote.gemini.askedAbout("Classify a message") != "" }
	k.act(t, "improvise", map[string]any{"what": "start", "name": "Salad"})
	k.operate(does(t, "", "", `improvise {"what":"note","text":"200 grams of falafel"}`))
	k.remote.telegram.receive(partnerA, "200 grams of falafel")
	k.waitForMessage(t, "to 101: Noted")
	if sorted() {
		t.Error("the message was sorted, although it is about the salad")
	}
	k.act(t, "improvise", map[string]any{"what": "finish"})
	k.clock.Advance(time.Hour)
	k.operate(does(t, "Good night!", ""))
	k.remote.telegram.receive(partnerB, "Good night")
	k.waitForMessage(t, "to 102: Good night!")
	if !sorted() {
		t.Error("nobody cooks any more, and the message was not sorted")
	}
}
