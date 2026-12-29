package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const improvisations = "/api/improvisations"

func improvised(id int64, action string) string {
	return strings.TrimSuffix(fmt.Sprintf("%s/%d/%s", improvisations, id, action), "/")
}

// improvise starts to cook without a recipe.
func (k kitchen) improvise(t *testing.T, title string) int64 {
	t.Helper()
	return call[domain.Improvisation](t, k, http.MethodPost, improvisations, map[string]any{"title": title}).ID
}

func (k kitchen) improvisation(t *testing.T, id int64) domain.Improvisation {
	t.Helper()
	return call[domain.Improvisation](t, k, http.MethodGet, improvised(id, ""), nil)
}

// notes says something, and waits until its ingredients are in the dish. Gemini finds them as "id product name change amount unit words; …", and thinks
// that the dish has this title.
func (k kitchen) notes(t *testing.T, id int64, said, title, found string) {
	t.Helper()
	var items []string
	for _, line := range strings.Split(found, "; ") {
		var ingredient, product int64
		var name, change, unit string
		var amount float64
		if _, err := fmt.Sscanf(line, "%d %d %s %s %g %s", &ingredient, &product, &name, &change, &amount, &unit); err != nil {
			continue
		}
		_, words, _ := strings.Cut(line, " "+unit+" ")
		share, of := 0.0, "rest"
		if unit == "%" || unit == "%package" {
			share, amount, unit, of = amount, 0, "g", strings.TrimPrefix(unit, "%")
		}
		items = append(items, fmt.Sprintf(`{"id":%d,"product_id":%d,"name":%q,"change":%q,"said":%q,"amount":%g,"unit":%q,"share":%g,"of":%q,"store_category":"other"}`,
			ingredient, product, name, change, words, amount, unit, share, of))
	}
	k.remote.gemini.when(fmt.Sprintf(`new_notes\":[\"%s`, said), fmt.Sprintf(`{"title":%q,"ingredients":[%s]}`, title, strings.Join(items, ",")))
	call[any](t, k, http.MethodPost, improvised(id, "notes"), map[string]any{"text": said})
	k.settled(t, id)
}

// settled waits until Gemini has read and written everything.
func (k kitchen) settled(t *testing.T, id int64) {
	t.Helper()
	eventually(t, "nothing is waiting", func() bool {
		i := k.improvisation(t, id)
		for _, n := range i.Notes {
			if n.State == domain.NotePending {
				return false
			}
		}
		return i.Writing != domain.WritingQueued
	})
}

// expectImprovisations compares all of them: "Tofu, cooking 5m: Tofu 300 g, Salt ?".
func (k kitchen) expectImprovisations(t *testing.T, when string, want ...string) {
	t.Helper()
	var all []string
	for _, s := range call[[]domain.ImprovisationSummary](t, k, http.MethodGet, improvisations, nil) {
		i, state := k.improvisation(t, s.ID), "paused"
		if s.CookingSince != nil {
			state = "cooking"
		}
		var in []string
		for _, item := range i.Ingredients {
			quantity := item.Quantity()
			if quantity == "" {
				quantity = "?"
			}
			in = append(in, item.Name+" "+quantity)
		}
		all = append(all, fmt.Sprintf("%s, %s %.0fm: %s", s.Title, state, s.Spent(k.clock.Now()).Minutes(), strings.Join(in, ", ")))
	}
	if got := strings.Join(all, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("%s:\n%s\nwant:\n%s", when, got, strings.Join(want, "\n"))
	}
}

// ate finishes an improvisation with a meal.
func (k kitchen) ate(t *testing.T, id int64, percent int) domain.Improvisation {
	t.Helper()
	return call[domain.Improvisation](t, k, http.MethodPost, improvised(id, "finish"), map[string]any{"meal": map[string]any{"date": today, "meal": "lunch", "person1_percent": percent}})
}

const writtenDish = `{"title":"Creamy Tofu","servings":2,"est_total_sec":1200,"steps":[
	{"title":"Fry the tofu","text":"Fry 300 g of tofu.","est_timer_sec":600},{"title":"Add the cream","text":"Stir in 250 g of cream.","est_timer_sec":0}]}`

func TestNotesBecomeADish(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu, cream := k.addProduct(t, measured("Tofu", "g", 400, 200)), k.addProduct(t, measured("Saure Sahne", "g", 500, 0))
	id := k.improvise(t, "Improvisation 2026-12-25") // the name of a model, and not of people
	k.notes(t, id, "I fry 300 grams of tofu", "", fmt.Sprintf("0 %d Tofu add 300 g 300 grams", tofu.ID))
	k.expectImprovisations(t, "nobody knows yet what it becomes", "Improvisation, cooking 0m: Tofu 300 g")
	if got := k.improvisation(t, id).Questions; len(got) != 1 || !strings.HasPrefix(got[0], "Who has eaten") {
		t.Errorf("questions = %q", got)
	}
	// Gemini takes the amount of the package, which nobody has said, and makes up an id.
	k.notes(t, id, "some salt, and sour cream", "Creamy tofu", fmt.Sprintf("0 0 salt add 0 g; 77 %d Cream add 500 g 500 g; 78 0 Ghost remove 5 g", cream.ID))
	k.expectImprovisations(t, "nothing is guessed", "Creamy tofu, cooking 0m: Tofu 300 g, Salt ?, Saure Sahne ?")
	if i := k.improvisation(t, id); strings.Join(i.Unknown, ", ") != "Salt, Saure Sahne" || i.IsNamed || i.Questions[0] != "How much is in it of Salt, Saure Sahne?" {
		t.Errorf("unknown = %v, named = %v", i.Unknown, i.IsNamed)
	}
	k.notes(t, id, "that was 200 g of cream", "", fmt.Sprintf("0 %d Cream add 200 g 200 g", cream.ID)) // the first amount is not added to anything
	k.notes(t, id, "50 more of the cream", "", fmt.Sprintf("0 %d Cream add 50 g 50 more", cream.ID))
	k.notes(t, id, "a spoon more of it", "", fmt.Sprintf("0 %d Cream add 1 tbsp a spoon", cream.ID))
	k.notes(t, id, "I stir it all", "", "")
	draft := k.improvisation(t, id)
	k.notes(t, id, "no salt after all", "", fmt.Sprintf("%d 0 Salt remove 0 g", draft.Ingredients[1].ID))
	k.notes(t, id, "the tofu gets brown", "", fmt.Sprintf("%d %d Tofu set 0 g", draft.Ingredients[0].ID, tofu.ID)) // says nothing about how much
	k.expectImprovisations(t, "corrected", "Creamy tofu, cooking 0m: Tofu 300 g, Saure Sahne 265 g")
	k.notes(t, id, "Tofu into the pan", "", fmt.Sprintf("0 %d Tofu add 100 %% Tofu", tofu.ID)) // the name does not say how much
	k.notes(t, id, "half a pack more of the tofu", "", fmt.Sprintf("0 %d Tofu add 50 %%package half a pack", tofu.ID))
	k.notes(t, id, "and all of the cream", "", fmt.Sprintf("0 %d Cream set 100 %% all of the cream", cream.ID))
	k.expectImprovisations(t, "parts of what there is", "Creamy tofu, cooking 0m: Tofu 400 g, Saure Sahne 500 g")
	if asked := k.remote.gemini.askedAbout("the tofu gets brown"); !strings.Contains(asked, "a spoon more") || strings.Contains(asked, "have, 400 g") {
		t.Error("Gemini does not know the earlier notes, or can take an amount from the fridge")
	}
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", id), map[string]any{"title": "Our Tofu"})
	k.notes(t, id, "it becomes a soup", "Tofu soup", "")
	k.expectImprovisations(t, "the name of people stays", "Our Tofu, cooking 0m: Tofu 400 g, Saure Sahne 500 g")
	call[any](t, k, http.MethodPost, fmt.Sprintf("/api/recipes/%d/undo", id), nil)
	k.expectImprovisations(t, "undone", "Our Tofu, cooking 0m: Tofu 400 g, Saure Sahne 265 g")
	if !k.improvisation(t, id).CanRedo {
		t.Error("what was undone cannot come back")
	}
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); len(list) != 0 {
		t.Errorf("recipes = %+v, want none", list)
	}
}

// Finishing is a pause. Going on with a dish, or correcting it afterwards, changes the same meal and takes nothing twice out of the fridge.
func TestAnImprovisationIsNeverOver(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu, cream := k.addProduct(t, measured("Tofu", "g", 400, 0)), k.addProduct(t, measured("Cream", "g", 500, 0))
	id := k.improvise(t, "Tofu")
	if code, _ := k.send(t, http.MethodPost, improvised(id, "finish"), map[string]any{"meal": map[string]any{"date": today, "meal": "lunch", "person1_percent": 50}}); code != http.StatusUnprocessableEntity {
		t.Errorf("eaten before anything is in it = %d, want 422", code)
	}
	k.notes(t, id, "100 grams of tofu", "", fmt.Sprintf("0 %d Tofu add 100 g 100 grams", tofu.ID))
	k.clock.Advance(10 * time.Minute)
	if got := k.ate(t, id, 50); len(got.Eaten) != 2 || len(got.Questions) != 0 || got.Eaten[0].Percent != 50 || got.CookingSince != nil {
		t.Errorf("finished = %+v", got)
	}
	k.expectLevels(t, "finished", "Cream have, 500 g; Tofu have, 300 g")
	k.expectParts(t, "finished", "person1 50% 72: Tofu 50/100 g", "person2 50% 72: Tofu 50/100 g")

	k.clock.Advance(time.Hour)
	k.notes(t, id, "there was cream in it, 40 g", "", fmt.Sprintf("0 %d Cream add 40 g 40 g", cream.ID)) // it is still paused
	k.expectImprovisations(t, "corrected later", "Tofu, paused 10m: Tofu 100 g, Cream 40 g")
	k.expectLevels(t, "corrected later", "Cream have, 460 g; Tofu have, 300 g")
	k.expectParts(t, "corrected later", "person1 50% 101: Tofu 50/100 g, Cream 20/40 g", "person2 50% 101: Tofu 50/100 g, Cream 20/40 g")

	call[any](t, k, http.MethodPost, improvised(id, "continue"), nil)
	k.clock.Advance(5 * time.Minute)
	k.notes(t, id, "no, 150 grams of tofu", "", fmt.Sprintf("0 %d Tofu set 150 g 150 grams", tofu.ID))
	call[any](t, k, http.MethodPost, improvised(id, "finish"), map[string]any{}) // the shares stay
	k.expectImprovisations(t, "finished again", "Tofu, paused 15m: Tofu 150 g, Cream 40 g")
	k.expectLevels(t, "finished again", "Cream have, 460 g; Tofu have, 250 g")
	k.ate(t, id, 100)
	k.expectParts(t, "only one has eaten", "person1 100% 274: Tofu 150/150 g, Cream 40/40 g")

	parts := k.entries(t)[0]
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/macros/dishes/%d", *parts.DishID), map[string]any{"parts": []map[string]any{{"id": parts.Parts[0].ID, "grams": 120}, {"product_id": cream.ID, "grams": 0}}})
	k.expectImprovisations(t, "corrected in the diary", "Tofu, paused 15m: Tofu 120 g")
	k.expectLevels(t, "corrected in the diary", "Cream have, 500 g; Tofu have, 280 g")

	call[any](t, k, http.MethodDelete, improvised(id, ""), nil)
	k.expectImprovisations(t, "deleted")
	k.expectLevels(t, "deleted", "Cream have, 500 g; Tofu have, 280 g")
	k.expectParts(t, "deleted", "person1 100% 173: Tofu 120/120 g")
}

func TestOneDishIsOnTheStove(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu := k.addProduct(t, measured("Tofu", "g", 400, 0))
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	first := k.improvise(t, "First")
	k.startTimer(t, "Oven", 600)
	k.notes(t, first, "100 grams of tofu", "", fmt.Sprintf("0 %d Tofu add 100 g 100 grams", tofu.ID))
	k.clock.Advance(3 * time.Minute)
	second := k.improvise(t, "Second")
	if again := k.improvise(t, ""); again != second {
		t.Errorf("an empty one stays on the stove: %d, want %d", again, second)
	}
	k.expectImprovisations(t, "a second dish", "Second, cooking 0m: ", "First, paused 3m: Tofu 100 g")
	k.expectLevels(t, "the first one is paused", "Tofu have, 300 g")
	k.clock.Advance(2 * time.Minute)
	k.changeTimer(t, call[kitchenTimers](t, k, http.MethodGet, "/api/timers", nil).Timers[0].ID, map[string]any{"add_seconds": 60})
	notes := k.improvisation(t, first).Notes
	if len(notes) != 3 || notes[2].Text != "Oven: 1 minute more" || len(k.improvisation(t, second).Notes) != 0 {
		t.Errorf("a timer belongs to the dish that it was started for: %+v", notes)
	}
	call[any](t, k, http.MethodPost, improvised(first, "continue"), nil)
	k.clock.Advance(time.Minute)
	k.expectImprovisations(t, "back to the first one", "First, cooking 4m: Tofu 100 g", "Second, paused 2m: ")
	k.expectLevels(t, "nothing leaves the fridge twice", "Tofu have, 300 g")

	k.cook(t, recipe)
	k.expectImprovisations(t, "a recipe on the stove", "Second, paused 2m: ", "First, paused 4m: Tofu 100 g")
	for name, c := range map[string]struct {
		path string
		body any
		want int
	}{
		"another dish while a recipe has steps and timers": {improvisations, map[string]any{}, 409},
		"go on meanwhile":             {improvised(second, "continue"), nil, 409},
		"cook it like a recipe":       {"/api/cooking/start", map[string]any{"recipe_id": first}, 422},
		"log it like a recipe":        {"/api/macros/diary", map[string]any{"date": today, "person": "person1", "meal": "lunch", "recipe_id": first, "percent": 50}, 422},
		"write without a word":        {improvised(second, "write"), map[string]any{}, 422},
		"a note for nothing":          {improvised(99, "notes"), map[string]any{"text": "more"}, 404},
		"read a note that is unknown": {improvised(first, "notes/99/read"), nil, 404},
	} {
		if code, answer := k.send(t, http.MethodPost, c.path, c.body); code != c.want {
			t.Errorf("%s: status %d, want %d: %s", name, code, c.want, answer)
		}
	}
	if code, _ := k.send(t, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", first), nil); code != http.StatusConflict {
		t.Errorf("deleted like a recipe = %d, want 409", code)
	}
}

func TestARecipeIsWrittenOfAnImprovisation(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu, cream := k.addProduct(t, measured("Tofu", "g", 400, 0)), k.addProduct(t, measured("Cream", "g", 500, 0))
	id := k.improvise(t, "")
	k.notes(t, id, "I fry 300 grams of tofu", "Tofu", fmt.Sprintf("0 %d Tofu add 300 g 300 grams", tofu.ID))
	k.clock.Advance(2 * time.Minute)
	k.startTimer(t, "Tofu", 600)
	watch := k.startTimer(t, "Baking", 0)
	k.notes(t, id, "250 of cream", "", fmt.Sprintf("0 %d Cream add 250 g 250", cream.ID))
	k.clock.Advance(12 * time.Minute)
	k.ate(t, id, 50)
	k.remote.gemini.when("What they said and did", writtenDish)
	call[any](t, k, http.MethodPost, improvised(id, "write"), map[string]any{})
	k.settled(t, id)
	question := k.remote.gemini.askedAbout("What they said and did")
	for _, part := range []string{"- Cream 250 g", "2026-12-25 18:42, said: I fry 300 grams of tofu", "2026-12-25 18:44, timer: Tofu: 10 minutes", "Baking has counted 12 minutes so far", "whole recipe is in English"} {
		if !strings.Contains(question, part) {
			t.Errorf("Gemini was not told %q", part)
		}
	}
	i := k.improvisation(t, id)
	if i.RecipeID == nil || i.Title != "Creamy Tofu" {
		t.Fatalf("written = %+v", i)
	}
	recipe := k.saved(t, *i.RecipeID)
	if recipe.Title != "Creamy Tofu" || len(recipe.Steps) != 2 || recipe.Steps[0].EstTimerSec != 600 || recipe.EstTotalSec != 1200 || !recipe.IsCooked || *recipe.LastActualSec != 840 || recipe.IsDraft || len(recipe.Ingredients) != 2 {
		t.Errorf("recipe = %+v", recipe)
	}
	if e := k.entries(t); len(e) != 2 || e[0].Name != "Creamy Tofu" || *e[0].RecipeID != recipe.ID {
		t.Errorf("diary = %+v", e)
	}

	k.changeTimer(t, watch.ID, map[string]any{"running": false})
	k.notes(t, id, "only 200 of tofu", "Nothing", fmt.Sprintf("0 %d Tofu set 200 g 200", tofu.ID))
	if got := k.saved(t, recipe.ID).Ingredients[0].Amount; got != 300 {
		t.Errorf("the recipe has %g g of tofu before somebody writes it again", got)
	}
	call[any](t, k, http.MethodPost, improvised(id, "write"), map[string]any{"title": "Our Tofu"})
	k.settled(t, id)
	again := k.saved(t, recipe.ID)
	if again.Title != "Our Tofu" || again.Ingredients[0].Amount != 200 || len(again.Steps) != 2 || !again.CanUndo || len(call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)) != 1 {
		t.Errorf("written again = %+v", again)
	}
	if e := k.entries(t); e[0].Name != "Our Tofu" {
		t.Errorf("the diary calls it %s", e[0].Name)
	}
	// They ate more of it in the evening, and mean the recipe.
	call[any](t, k, http.MethodPost, "/api/macros/diary", map[string]any{"date": today, "person": "person1", "meal": "dinner", "recipe_id": recipe.ID, "percent": 10})
	if e := k.entries(t); len(e) != 3 || *e[2].DishID != *e[0].DishID {
		t.Errorf("not the same dish: %+v", e)
	}

	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/recipes/%d/lock", recipe.ID), map[string]any{"locked": true})
	if code, answer := k.send(t, http.MethodPost, improvised(id, "write"), map[string]any{}); code != http.StatusConflict || !strings.Contains(string(answer), "locked") {
		t.Errorf("a locked recipe = %d %s", code, answer)
	}
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/recipes/%d/lock", recipe.ID), map[string]any{"locked": false})
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	call[any](t, k, http.MethodPost, improvised(id, "write"), map[string]any{})
	k.settled(t, id)
	if i := k.improvisation(t, id); i.RecipeID == nil || *i.RecipeID == recipe.ID {
		t.Errorf("no new recipe after the old one was deleted: %+v", i)
	}
}

func TestSplitAndMergeImprovisations(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu, cream, rice := k.addProduct(t, measured("Tofu", "g", 400, 0)), k.addProduct(t, measured("Cream", "g", 500, 0)), k.addProduct(t, measured("Rice", "g", 900, 0))
	id := k.improvise(t, "Dinner")
	k.notes(t, id, "100 grams of tofu", "", fmt.Sprintf("0 %d Tofu add 100 g 100 grams", tofu.ID))
	k.notes(t, id, "50 grams of cream for the salad", "", fmt.Sprintf("0 %d Cream add 50 g 50 grams", cream.ID))
	k.notes(t, id, "100 grams of rice for the salad", "", fmt.Sprintf("0 %d Rice add 100 g 100 grams", rice.ID))
	k.clock.Advance(9 * time.Minute)
	k.ate(t, id, 60)
	entry := k.entries(t)[0]
	k.correct(t, entry.ID, map[string]any{"parts": []map[string]any{{"id": entry.Parts[2].ID, "grams": 10}}}) // person1 hardly had any rice
	k.expectParts(t, "eaten", "person1 60% 144: Tofu 60/100 g, Cream 30/50 g, Rice 10/100 g", "person2 40% 144: Tofu 40/100 g, Cream 20/50 g, Rice 40/100 g")

	i := k.improvisation(t, id)
	parts := map[string]any{"title": "Salad", "rest_title": "Tofu with salad", "ingredient_ids": []int64{i.Ingredients[1].ID, i.Ingredients[2].ID}, "note_ids": []int64{i.Notes[1].ID, i.Notes[2].ID}}
	salad := call[domain.Improvisation](t, k, http.MethodPost, improvised(id, "split"), parts)
	if len(salad.Notes) != 2 || len(k.improvisation(t, id).Notes) != 1 || salad.CanUndo {
		t.Errorf("salad = %+v", salad)
	}
	k.expectImprovisations(t, "split", "Salad, paused 0m: Cream 50 g, Rice 100 g", "Tofu with salad, paused 9m: Tofu 100 g")
	k.expectParts(t, "split", "person1 60% 86: Tofu 60/100 g", "person2 40% 58: Tofu 40/100 g", "person1 60% 58: Cream 30/50 g, Rice 10/100 g", "person2 40% 86: Cream 20/50 g, Rice 40/100 g")
	k.expectLevels(t, "split", "Cream have, 450 g; Rice have, 800 g; Tofu have, 300 g")

	for name, body := range map[string]map[string]any{
		"nothing to split": {"title": "Nothing"}, "all of it": {"title": "All", "ingredient_ids": []int64{salad.Ingredients[0].ID, salad.Ingredients[1].ID}, "note_ids": []int64{salad.Notes[0].ID, salad.Notes[1].ID}},
	} {
		if code, _ := k.send(t, http.MethodPost, improvised(salad.ID, "split"), body); code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	if code, _ := k.send(t, http.MethodPost, improvised(id, "split"), parts); code != http.StatusNotFound {
		t.Errorf("split what it does not have = %d, want 404", code)
	}
	k.expectImprovisations(t, "nothing has changed", "Salad, paused 0m: Cream 50 g, Rice 100 g", "Tofu with salad, paused 9m: Tofu 100 g")

	k.notes(t, salad.ID, "and 20 grams of tofu in the salad", "", fmt.Sprintf("0 %d Tofu add 20 g 20 grams", tofu.ID))
	k.ate(t, salad.ID, 100) // only person1 had it, after all
	call[any](t, k, http.MethodPost, improvised(id, "merge"), map[string]any{"other_id": salad.ID})
	k.expectImprovisations(t, "merged", "Tofu with salad, paused 9m: Tofu 120 g, Cream 50 g, Rice 100 g")
	k.expectParts(t, "merged", "person1 85.19% 331: Tofu 80/120 g, Cream 50/50 g, Rice 100/100 g", "person2 14.81% 58: Tofu 40/120 g, Cream 0/50 g, Rice 0/100 g")
	k.expectLevels(t, "merged", "Cream have, 450 g; Rice have, 800 g; Tofu have, 280 g")
	if code, _ := k.send(t, http.MethodPost, improvised(id, "merge"), map[string]any{"other_id": id}); code != http.StatusUnprocessableEntity {
		t.Errorf("merged with itself = %d, want 422", code)
	}

	// Something that nobody has logged was eaten like the rest.
	sauce := k.improvise(t, "Sauce")
	k.notes(t, sauce, "27 grams of cream", "", fmt.Sprintf("0 %d Cream add 27 g 27 grams", cream.ID))
	call[any](t, k, http.MethodPost, improvised(sauce, "finish"), map[string]any{})
	call[any](t, k, http.MethodPost, improvised(sauce, "merge"), map[string]any{"other_id": id})
	k.expectImprovisations(t, "the other way round", "Sauce, paused 9m: Tofu 120 g, Rice 100 g, Cream 77 g")
	k.expectParts(t, "the other way round", "person1 85.19% 364: Tofu 80/120 g, Rice 100/100 g, Cream 73/77 g", "person2 14.81% 63: Tofu 40/120 g, Rice 0/100 g, Cream 4/77 g")
	k.expectLevels(t, "the other way round", "Cream have, 423 g; Rice have, 800 g; Tofu have, 280 g")
}

// Somebody can eat from the same dish twice, or from two dishes at different meals. Merging the dishes changes no day of the diary.
func TestMergingKeepsEveryMeal(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu, rice := k.addProduct(t, measured("Tofu", "g", 400, 0)), k.addProduct(t, measured("Rice", "g", 900, 0))
	id := k.improvise(t, "Tofu")
	k.notes(t, id, "100 grams of tofu", "", fmt.Sprintf("0 %d Tofu add 100 g 100 grams", tofu.ID))
	k.ate(t, id, 50)
	k.remote.gemini.when("What they said and did", writtenDish)
	call[any](t, k, http.MethodPost, improvised(id, "write"), map[string]any{})
	k.settled(t, id)
	recipe := *k.improvisation(t, id).RecipeID
	k.correct(t, k.entries(t)[1].ID, map[string]any{"percent": 30})
	call[any](t, k, http.MethodPost, "/api/macros/diary", map[string]any{"date": today, "person": "person1", "meal": "dinner", "recipe_id": recipe, "percent": 20})
	side := k.improvise(t, "Rice")
	k.notes(t, side, "300 grams of rice", "", fmt.Sprintf("0 %d Rice add 300 g 300 grams", rice.ID))
	k.ate(t, side, 100)
	k.expectParts(t, "eaten", "person1 50% 72: Tofu 50/100 g", "person2 30% 43: Tofu 30/100 g", "person1 20% 29: Tofu 20/100 g", "person1 100% 432: Rice 300/300 g")

	call[any](t, k, http.MethodPost, improvised(id, "merge"), map[string]any{"other_id": side})
	k.expectParts(t, "merged", "person1 87.5% 504: Tofu 50/100 g, Rice 300/300 g", "person2 7.5% 43: Tofu 30/100 g, Rice 0/300 g", "person1 5% 29: Tofu 20/100 g, Rice 0/300 g")
	if e := k.entries(t); e[0].Meal != "lunch" || e[2].Meal != "dinner" {
		t.Errorf("meals = %s and %s, want lunch and dinner", e[0].Meal, e[2].Meal)
	}
	// Nobody has more of what is added now than there is.
	k.notes(t, id, "200 more of the rice", "", fmt.Sprintf("0 %d Rice add 200 g 200 more", rice.ID))
	k.notes(t, id, "80 grams of cream", "", fmt.Sprintf("0 %d Cream add 80 g 80 grams", k.addProduct(t, measured("Cream", "g", 500, 0)).ID))
	k.expectParts(t, "more of it", "person1 87.5% 893: Tofu 50/100 g, Rice 500/500 g, Cream 70/80 g", "person2 7.5% 52: Tofu 30/100 g, Rice 0/500 g, Cream 6/80 g", "person1 5% 35: Tofu 20/100 g, Rice 0/500 g, Cream 4/80 g")

	// The other way round, the dinner has nothing to be added to.
	late := k.improvise(t, "Late")
	k.notes(t, late, "20 grams of tofu", "", fmt.Sprintf("0 %d Tofu add 20 g 20 grams", tofu.ID))
	call[any](t, k, http.MethodPost, improvised(late, "finish"), map[string]any{"meal": map[string]any{"date": today, "meal": "snack", "person1_percent": 0}})
	call[any](t, k, http.MethodPost, improvised(late, "merge"), map[string]any{"other_id": id})
	var meals []string
	for _, e := range k.entries(t) {
		meals = append(meals, fmt.Sprintf("%s %s %.0f", e.Person, e.Meal, e.Kcal))
	}
	slices.Sort(meals)
	if got, want := strings.Join(meals, ", "), "person1 dinner 35, person1 lunch 893, person2 lunch 52, person2 snack 29"; got != want {
		t.Errorf("meals = %s, want %s", got, want)
	}
}

// Nothing that people say gets lost, also when Gemini does not answer.
func TestImprovisingWithoutGemini(t *testing.T) {
	k := start(t)
	id := k.improvise(t, "Onions")
	call[any](t, k, http.MethodPost, improvised(id, "notes"), map[string]any{"text": "  Now I chop two onions and fry them,\n slowly.  "})
	k.ate(t, id, 50) // the diary follows, when somebody has read the note
	k.remote.gemini.set("", down(400))
	k.runJobs(t)
	k.settled(t, id)
	note := k.improvisation(t, id).Notes[0]
	if note.State != domain.NoteFailed || note.Text != "Now I chop two onions and fry them, slowly." {
		t.Errorf("note = %+v", note)
	}
	call[any](t, k, http.MethodPost, improvised(id, "write"), map[string]any{})
	k.settled(t, id)
	if got := k.improvisation(t, id); got.Writing != domain.WritingFailed || got.RecipeID != nil || len(got.Notes) != 1 {
		t.Errorf("not written = %+v", got)
	}
	call[any](t, k, http.MethodPost, improvised(id, fmt.Sprintf("notes/%d/read", note.ID)), nil) // somebody tries it again, and Gemini still does not answer
	k.settled(t, id)
	onions := k.addProduct(t, measured("Onions", "g", 500, 0))
	k.edit(t, id, map[string]any{"ingredients": []map[string]any{{"name": "Onions", "amount": 200, "unit": "g"}}})
	k.expectParts(t, "added by hand", "person1 50% 144: Onions 100/200 g", "person2 50% 144: Onions 100/200 g")
	if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/recipes/%d", id), map[string]any{"steps": []map[string]any{{"title": "Fry"}}}); code != http.StatusUnprocessableEntity {
		t.Errorf("a step in an improvisation = %d, want 422", code)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", onions.ID), nil)
	k.expectParts(t, "the diary remembers what is gone", "person1 50% 144: Onions 100/200 g", "person2 50% 144: Onions 100/200 g")
}

// Correcting the dish in the diary is the same for an improvisation as for a recipe.
func TestACorrectionOfAnImprovisedDish(t *testing.T) {
	k := start(t)
	onions, tofu := k.addProduct(t, measured("Onions", "g", 500, 0)), k.addProduct(t, measured("Tofu", "g", 400, 0))
	id := k.improvise(t, "Onions")
	k.edit(t, id, map[string]any{"ingredients": []map[string]any{{"name": "Onions", "amount": 200, "unit": "g"}}})
	k.ate(t, id, 50)
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", onions.ID), nil)
	dish := *k.entries(t)[0].DishID
	correct := func(want int, parts ...map[string]any) {
		t.Helper()
		if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/dishes/%d", dish), map[string]any{"parts": parts}); code != want {
			t.Errorf("corrected with %v = %d %s, want %d", parts, code, answer, want)
		}
	}
	part := partID(t, k.entries(t)[0], "Onions")

	correct(http.StatusNoContent, map[string]any{"id": part, "grams": 100})
	k.expectParts(t, "a product that is gone", "person1 50% 72: Onions 50/100 g", "person2 50% 72: Onions 50/100 g")
	k.expectImprovisations(t, "a product that is gone", "Onions, paused 0m: Onions 100 g")
	correct(http.StatusNoContent, map[string]any{"product_id": tofu.ID, "grams": 200}, map[string]any{"product_id": tofu.ID, "grams": 100},
		map[string]any{"id": part, "grams": 0}, map[string]any{"id": part, "grams": 150})
	k.expectParts(t, "the last word counts", "person1 50% 180: Onions 75/150 g, Tofu 50/100 g", "person2 50% 180: Onions 75/150 g, Tofu 50/100 g")
	k.expectImprovisations(t, "the last word counts", "Onions, paused 0m: Onions 150 g, Tofu 100 g")
	k.expectLevels(t, "the last word counts", "Tofu have, 300 g")
	correct(http.StatusNoContent, map[string]any{"product_id": tofu.ID, "grams": 0}, map[string]any{"product_id": tofu.ID, "grams": 50})
	correct(http.StatusUnprocessableEntity, map[string]any{"grams": 1})
	correct(http.StatusNotFound, map[string]any{"id": 999, "grams": 1})
	correct(http.StatusNotFound, map[string]any{"product_id": 999, "grams": 1})
	k.expectParts(t, "nobody has said which part", "person1 50% 144: Onions 75/150 g, Tofu 25/50 g", "person2 50% 144: Onions 75/150 g, Tofu 25/50 g")

	// They have bought onions again. These are not in the dish as well.
	k.addProduct(t, measured("Onions", "g", 1000, 0))
	k.edit(t, id, map[string]any{"ingredients": []map[string]any{{"id": k.improvisation(t, id).Ingredients[0].ID, "amount": 100}}})
	k.expectParts(t, "the product is back", "person1 50% 108: Onions 50/100 g, Tofu 25/50 g", "person2 50% 108: Onions 50/100 g, Tofu 25/50 g")
	k.expectLevels(t, "the product is back", "Onions have, 1 kg; Tofu have, 350 g")
	correct(http.StatusNoContent, map[string]any{"id": part, "grams": 0})
	k.expectImprovisations(t, "without onions", "Onions, paused 0m: Tofu 50 g")
}

func TestVoiceNotesWhatPeopleImprovise(t *testing.T) {
	k := start(t)
	k.hears("Now two onions", "note", "", 0, 0)
	k.hears("Five minutes for the onions", "timer", "Onions", 5, 0)
	k.hears("I put in paprika", "note", "", 0, 0)
	salad := k.improvise(t, "Salad")
	call[any](t, k, http.MethodPost, improvised(salad, "notes"), map[string]any{"text": "tomatoes"})
	id := k.improvise(t, "Onions with salad")
	k.conversation(t, "en", []voiceLine{
		{"Now two onions", "Noted.", 0},
		{"Five minutes for the onions", "Started: Onions, 5 minutes left.", 0},
		{"next", "No timer is running.", 0},
	})
	asked := k.remote.gemini.askedAbout("They said: Five minutes for the onions")
	if !strings.Contains(asked, "They improvise a dish") || !strings.Contains(asked, "Noted: Now two onions") || !strings.Contains(asked, `paused, so they can go on with them: \"Salad\"`) {
		t.Error("the voice does not know what they are doing")
	}
	if notes := k.improvisation(t, id).Notes; len(notes) != 2 || notes[0].Text != "Now two onions" || notes[1].Text != "Onions: 5 minutes" {
		t.Errorf("notes = %+v", notes)
	}
	k.operate(plan(t, "Only you can do that, on its page.", 0, "DELETE "+improvised(salad, "")), plan(t, "Only you can do that, on its page.", 0))
	k.remote.gemini.when("They said: The salad had cheese, 50 g", `{"heard":"The salad had cheese, 50 g","kind":"note","dish":"salad"}`)
	k.hears("Delete the salad", "app", "", 0, 0)
	if got := k.say(t, "The salad had cheese, 50 g"); got != "Noted for Salad." || len(k.improvisation(t, salad).Notes) != 2 {
		t.Errorf("a note about a paused dish: %q", got)
	}
	if got := k.say(t, "Delete the salad"); got != "Only you can do that, on its page." || len(k.improvisation(t, salad).Notes) != 2 {
		t.Errorf("deleted by the assistant: %q", got)
	}
	if seen := k.seen(); !strings.Contains(seen, `"title":"Salad"`) || !strings.Contains(seen, `"text":"Now two onions"`) {
		t.Error("the assistant does not know the improvisations")
	}

	// Their answer has more in it than a note.
	k.hears("We are done", "app", "", 0, 0)
	k.hears("Two onions, and Alex had all", "note", "", 0, 0)
	k.operate(plan(t, "Who has eaten how much?", 0, "POST "+improvised(id, "finish")+" {}"), plan(t, "It is in the diary.", 0), plan(t, "Added paprika.", 0))
	if got := k.say(t, "We are done"); got != "Who has eaten how much?" || k.improvisation(t, id).CookingSince != nil {
		t.Errorf("finished by voice: %q", got)
	}
	if got := k.say(t, "Two onions, and Alex had all"); got != "It is in the diary." || len(k.improvisation(t, id).Notes) != 2 {
		t.Errorf("an answer is not only a note: %q", got)
	}
	// with a recipe on the stove, that is a change of it
	if got := k.say(t, "I put in paprika"); got != "Added paprika." {
		t.Errorf("without an improvised dish: %q", got)
	}
}
