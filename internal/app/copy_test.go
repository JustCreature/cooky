package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// eatenAt describes a meal: "Alex Oat bites 80 g 360, Kim Oat bites 80 g 360".
func (k kitchen) eatenAt(t *testing.T, date, meal string) string {
	t.Helper()
	var all []string
	for _, e := range call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+date, nil) {
		if e.Meal == meal {
			all = append(all, strings.TrimSpace(fmt.Sprintf("%s %s %s %.0f", map[string]string{"person1": "Alex", "person2": "Kim"}[e.Person], e.Name, e.Amount, e.Kcal)))
		}
	}
	return strings.Join(all, ", ")
}

func with(body map[string]any, more ...any) map[string]any {
	for i := 0; i < len(more); i += 2 {
		body[more[i].(string)] = more[i+1]
	}
	return body
}

// It took nine tries and two and a half minutes to log a breakfast that was in the diary already.
func TestTheSameBreakfastAsLastWeek(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	had := func(date, meal, name, one, other string, kcal float64) {
		t.Helper()
		k.act(t, "eat", with(ate2(name, meal, one, other), "date", date, "values", map[string]any{"of": one, "kcal": kcal, "protein": 3, "fat": 5, "carbs": 9, "source": "manual"}))
	}
	had("2026-12-18", "breakfast", "Crunch & Crisp", "80 g", "80 g", 360)
	had("2026-12-18", "breakfast", "Kefir 2%", "300 g", "300 g", 150)
	had("2026-12-20", "breakfast", "Crunch & Crisp", "20 g", "20 g", 90)
	had("2026-12-21", "snack", "Kefir 2%", "100 g", "100 g", 50)
	had("2026-12-22", "dinner", "Moussaka", "1 plate", "", 700)
	k.remote.gemini.set("", down(503)) // nobody has to ask it
	copied := func(more ...any) map[string]any { return with(map[string]any{"meal": "breakfast"}, more...) }
	both := []string{"Crunch and Crisp", "kefir"}
	k.steps(t, []step{
		{"copy_eaten", copied("then_to", "2026-12-20"), "422"},
		{"copy_eaten", copied("foods", []string{"caviar"}), "404"},
		{"copy_eaten", copied("foods", both, "whole", true, "then_meal", "breakfast", "for", "both"), "The same as for breakfast on 2026-12-18. " +
			"Logged for breakfast: Crunch & Crisp, 80 g each for Alex and Kim, 360 kcal each. Logged for breakfast: Kefir 2%, 300 g each for Alex and Kim, 150 kcal each."},
		{"copy_eaten", copied("foods", both, "then_meal", "breakfast"), "The same as for breakfast on 2026-12-18. " + // they say it twice
			"Already in the diary for breakfast: Crunch & Crisp, 80 g each for Alex and Kim, 360 kcal each. Already in the diary for breakfast: Kefir 2%, 300 g each for Alex and Kim, 150 kcal each."},
		{"copy_eaten", copied("foods", []string{"kefir"}, "meal", "snack", "for", "person1", "then_date", "2026-12-17"), // about a week ago, and there is a newer one
			"The same as for breakfast on 2026-12-18. Logged as a snack: Kefir 2%, 300 g for Alex, 150 kcal."},
		{"copy_eaten", copied("foods", []string{"moussaka"}, "for", "both", "meal", "lunch", "then_date", "2026-12-14", "then_to", "2026-12-20"), // it was another week
			"The same as for dinner on 2026-12-22. Logged for lunch: Moussaka, 1 plate each for Alex and Kim, 700 kcal each."},
	})
	if got := k.eatenAt(t, today, "breakfast"); got != "Alex Crunch & Crisp 80 g 360, Kim Crunch & Crisp 80 g 360, Alex Kefir 2% 300 g 150, Kim Kefir 2% 300 g 150" {
		t.Errorf("breakfast = %s", got)
	}
	k.clock.Advance(24 * time.Hour)
	k.steps(t, []step{
		{"eat", ate2("Kefir 2%", "breakfast", "?", "?"), "? The last time, it was 300 g. How much of Kefir 2% did Alex and Kim have?"},
		{"eat", ate2("Kefir 2%", "breakfast", "same", "150 g"), "Logged for breakfast: Kefir 2%, 300 g for Alex, 150 kcal, and 150 g for Kim, 75 kcal."},
		{"eat", ate2("Caviar", "breakfast", "the same", ""), "? How much of Caviar did Alex have?"},
	})
}

// One food of a meal with many others, and also one that was only a part of a dish.
func TestOneFoodOfLastWeekAgain(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.knowsVinegar()
	k.addProduct(t, measured("Cabbage", "g", 2000, 0))
	recipe := slaw(t, k)
	k.eat(t, recipe, "person1", 50) // with 250 g of cabbage and 15 g of vinegar
	for _, food := range []string{"Bun", "Chicken patty", "Ketchup", "Pickles", "Corn", "Iced tea"} {
		k.act(t, "eat", with(ate2(food, "dinner", "90 g", "40 g"), "values", map[string]any{"of": "100 g", "kcal": 200, "protein": 18, "fat": 12, "carbs": 5, "source": "manual"}))
	}
	k.clock.Advance(3 * 24 * time.Hour)
	again := func(food, who string, more ...any) map[string]any {
		return with(map[string]any{"foods": []string{food}, "meal": "dinner", "for": who}, more...)
	}
	k.steps(t, []step{
		{"copy_eaten", again("patty", "person1", "then_date", "2026-12-27"), "? There was no patty on that day, and the last time was for dinner on 2026-12-25. Shall I take that?"},
		{"copy_eaten", again("chicken patty", "person1", "then_date", "2026-12-23"), "The same as for dinner on 2026-12-25. Logged for dinner: Chicken patty, 90 g for Alex, 180 kcal."},
		{"copy_eaten", again("cabbage", "person2"), "The same as for dinner on 2026-12-25. Logged for dinner: Cabbage, 250 g for Kim, 360 kcal."}, // only Alex had it then
		{"copy_eaten", again("vinegar", "person1"), "The same as for dinner on 2026-12-25. Logged for dinner: Vinegar, 15 g for Alex, 3 kcal."},
		{"copy_eaten", again("", "both", "foods", []string{"corn", "caviar"}), "The same as for dinner on 2026-12-25. Logged for dinner: Corn, 90 g for Alex, 180 kcal, and 40 g for Kim, 80 kcal. Caviar is not in the diary."},
	})
	if got := k.eatenAt(t, "2026-12-28", "dinner"); got != "Alex Chicken patty 90 g 180, Kim Cabbage 250 g 360, Alex Vinegar 15 g 3, Alex Corn 90 g 180, Kim Corn 40 g 80" {
		t.Errorf("dinner = %s", got)
	}
	if left := *k.known(t, "Cabbage").Quantity; left != 1250 {
		t.Errorf("%.0f g of cabbage are left, want 1250", left)
	}
}

// A dish and something from the fridge are more than their calories: the dish keeps its ingredients, and the fridge has less.
func TestTheSameDinnerAsYesterday(t *testing.T) {
	k := atHome(t)
	k.addProduct(t, measured("Yoghurt", "g", 1000, 0))
	k.addProduct(t, measured("Cabbage", "g", 1000, 0))
	k.knowsVinegar()
	recipe := slaw(t, k)
	k.eat(t, recipe, "person1", 60)
	k.eat(t, recipe, "person2", 40)
	k.steps(t, []step{{"eat", ate2("Yoghurt", "dinner", "200 g", "100 g"), "Logged for dinner: Yoghurt, 200 g for Alex, 288 kcal, and 100 g for Kim, 144 kcal."}})
	before := k.eatenAt(t, today, "dinner")
	k.clock.Advance(24 * time.Hour)
	outcome := call[domain.Outcome](t, k, http.MethodPost, "/api/actions/copy_eaten", map[string]any{"meal": "dinner", "then_meal": "dinner"})
	if !outcome.Done || !strings.HasPrefix(outcome.Text, "The same as for dinner yesterday. ") {
		t.Errorf("outcome = %+v", outcome)
	}
	if now := k.eatenAt(t, "2026-12-26", "dinner"); now != before || strings.Count(now, "Coleslaw") != 2 {
		t.Errorf("today: %s\nyesterday: %s", now, before)
	}
	if left := *k.known(t, "Yoghurt").Quantity; left != 400 {
		t.Errorf("%.0f g of yoghurt are left, want 400", left)
	}

	// The recipe is gone, and the calories are still known.
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	k.clock.Advance(24 * time.Hour)
	k.act(t, "copy_eaten", map[string]any{"meal": "dinner", "foods": []string{"slaw"}, "then_date": today})
	if now := k.eatenAt(t, "2026-12-27", "dinner"); strings.Count(now, "Coleslaw") != 2 || strings.Contains(now, "Yoghurt") || !strings.Contains(before, strings.Split(now, ", ")[0]) {
		t.Errorf("without the recipe: %s\nbefore: %s", now, before)
	}
}

// "Alex had the same breakfast as yesterday" gave Alex the eggs of Kim.
func TestTheSameMealOfOnePerson(t *testing.T) {
	k := atHome(t)
	k.addProduct(t, measured("Yoghurt", "g", 1000, 0))
	k.act(t, "eat", ate2("Yoghurt", "breakfast", "150 g", ""))
	k.act(t, "eat", ate2("Eier Größe M", "breakfast", "", "2 pcs"))
	k.clock.Advance(24 * time.Hour)
	same := func(who string) map[string]any {
		return map[string]any{"meal": "breakfast", "whole": true, "then_meal": "breakfast", "then_date": today, "for": who}
	}
	k.act(t, "copy_eaten", same("person1"))
	if got := k.eatenAt(t, "2026-12-26", "breakfast"); got != "Alex Yoghurt 150 g 216" {
		t.Errorf("Alex has the breakfast of yesterday: %s", got)
	}
	k.act(t, "copy_eaten", same("both"))
	if got := k.eatenAt(t, "2026-12-26", "breakfast"); strings.Count(got, ", ") != 1 || !strings.Contains(got, "Kim Eier Größe M 2 pcs") {
		t.Errorf("both have the breakfast of yesterday: %s", got)
	}
	k.clock.Advance(24 * time.Hour)
	k.act(t, "eat", with(ate2("Yoghurt", "dinner", "50 g", ""), "date", "2026-12-26"))
	k.act(t, "copy_eaten", map[string]any{"meal": "dinner", "whole": true, "then_meal": "dinner", "then_date": "2026-12-26", "for": "person2"}) // Kim had no dinner then
	if got := k.eatenAt(t, "2026-12-27", "dinner"); got != "Kim Yoghurt 50 g 72" {
		t.Errorf("Kim has the dinner of Alex: %s", got)
	}
}

// A model estimated that a döner has 0 kcal, and a whole one 220, and the app would have believed the first one for ever.
func TestADoenerWithoutCalories(t *testing.T) {
	k := atHome(t)
	k.remote.gemini.eats("Döner", 0)
	k.remote.gemini.eats("Döner, 1 whole", 220, 12, 11, 17, 2, 400)
	k.remote.gemini.eats("Water", 0)
	all := ate2("Döner", "lunch", "", "all")
	all["elsewhere"] = true
	k.steps(t, []step{
		{"eat", all, "Logged for lunch: Döner, 100% for Kim, 880 kcal."},
		{"eat", ate2("Water", "lunch", "200 ml", ""), "Logged for lunch: Water, 200 ml for Alex, 0 kcal."},
	})
	k.remote.gemini.set("", down(503)) // both are known now
	k.steps(t, []step{{"eat", ate2("Water", "dinner", "", "300 ml"), "Logged for dinner: Water, 300 ml for Kim, 0 kcal."}})
}

// What somebody says right after a new recipe is an ingredient, until they say that they have eaten it.
func TestIngredientsAreNotEaten(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.operate(
		does(t, "", "", `save_recipe {"title":"Falafel Bowl","ingredients":[{"name":"Falafel","amount":""}],"steps":[{"step":1,"title":"Fry","text":"Fry them."}]}`),
		does(t, "", "", `eat {"food":"Falafel","meal":"dinner","person1":"120 g"}`), does(t, "", "", `change_recipe {"recipe":"Falafel Bowl","ingredients":[{"name":"Falafel","amount":"120 g"}]}`),
		does(t, "", "", `eat {"food":"Falafel","meal":"dinner","person1":"60 g"}`),
	)
	for i, said := range []struct{ text, reply string }{
		{"Make a recipe called Falafel Bowl with falafel", "The recipe Falafel Bowl is saved"},
		{"120 grams of the falafel", "Changed in Falafel Bowl: 120 g Falafel"},
		{"And Alex had 60 grams of falafel", "Logged for dinner: Falafel, 60 g for Alex"},
	} {
		k.remote.telegram.receive(partnerA, said.text)
		eventually(t, fmt.Sprint("answer ", i), func() bool { return strings.Count(k.remote.telegram.messages(), "to 101: ") == i+1 })
		if got := k.remote.telegram.messages(); !strings.Contains(got, said.reply) {
			t.Errorf("%s: %s", said.text, got)
		}
	}
	if got := k.eatenAt(t, today, "dinner"); !strings.HasPrefix(got, "Alex Falafel 60 g") || strings.Contains(got, ",") {
		t.Errorf("dinner = %s", got)
	}
	k.steps(t, []step{{"change_recipe", map[string]any{"recipe": "Falafel Bowl", "ingredients": []map[string]any{{"name": "Pommes frites", "amount": ""}}, "remove": []string{"Falafel"}}, "Changed in Falafel Bowl: 120 g Pommes frites instead of Falafel."}})
}

func TestTheDiaryOfSomeDays(t *testing.T) {
	k := atHome(t)
	for _, date := range []string{"2026-12-10", "2026-12-20"} {
		call[any](t, k, http.MethodPost, "/api/macros/diary", map[string]any{
			"date": date, "person": "person1", "meal": "breakfast", "name": "Crunch & Crisp", "macros": map[string]any{"kcal": 360, "protein": 3, "fat": 15, "carbs": 21},
		})
	}
	const entry = "What they had, the newest first. copy_eaten logs one of these once more:\n2026-12-20 | breakfast | Alex | Crunch & Crisp | nobody has said how much | 360 kcal 3 P 15 F 21 C"
	k.steps(t, []step{
		{"look_up", map[string]any{"what": "eaten"}, entry},
		{"look_up", map[string]any{"what": "eaten", "date": "2026-12-15", "to": "2026-12-25", "meal": "breakfast"}, entry},
		{"look_up", map[string]any{"what": "eaten", "date": "2026-12-15", "meal": "lunch"}, "404"},
		{"look_up", map[string]any{"what": "product", "name": "Crunch and Crisp"}, "It is not in the fridge, but in the diary. " + entry + "\n2026-12-10 | breakfast | Alex | Crunch & Crisp | nobody has said how much | 360 kcal 3 P 15 F 21 C"},
		{"look_up", map[string]any{"what": "product", "name": "caviar"}, "404"},
	})
}

// "400 ml of milk for both me and Kim" were 200 ml each, and a chocolate got the calories of a guess, although the diary knew them.
func TestWhatModelsGetWrongAboutAMeal(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.addProduct(t, measured("Milk", "ml", 1000, 1000))
	k.remote.gemini.eats("Crunch Crisp, 1 whole", 450, 6, 25, 52, 2, 160)
	body := ate2("Crunch Crisp", "breakfast", "80 g", "")
	body["date"], body["values"] = "2026-12-20", map[string]any{"of": "100 g", "kcal": 450, "protein": 6, "fat": 25, "carbs": 52, "source": "manual"}
	call[any](t, k, http.MethodPost, "/api/actions/eat", body)
	for i, said := range []struct{ text, action, reply string }{
		{"Add 400 milliliters of milk for both me and Kim", `eat {"food":"Milk","meal":"breakfast","person1":"200 ml","person2":"200 ml"}`, "Milk, 400 ml each"},
		{"We shared 400 milliliters of milk for lunch", `eat {"food":"Milk","meal":"lunch","person1":"200 ml","person2":"200 ml"}`, "Milk, 200 ml each"},
		{"200 ml of milk for each of us, the 400 ml are for later", `eat {"food":"Milk","meal":"dinner","person1":"200 ml","person2":"200 ml"}`, "Milk, 200 ml each"},
		{
			"We had the whole Crunch Crisp, 50/50", `eat {"food":"Crunch Crisp","meal":"snack","person1":"50%","person2":"50%","shared":"all","values":{"of":"100 g","kcal":600,"protein":6,"fat":40,"carbs":50,"source":"estimate"}}`,
			"Crunch Crisp, 50% each for Alex and Kim, 360 kcal each",
		},
		{"The same amount of Crunch Crisp as last time for my breakfast, and 30 g for Kim", `eat {"food":"Crunch Crisp","meal":"breakfast","person1":"40 g","person2":"30 g"}`, "Crunch Crisp, 50% for Alex, 360 kcal, and 30 g for Kim, 135 kcal"},
	} {
		k.operate(does(t, "", "", said.action))
		k.remote.telegram.receive(partnerA, said.text)
		eventually(t, fmt.Sprint("answer ", i), func() bool { return strings.Count(k.remote.telegram.messages(), "to 101: ") == i+1 })
		if got := k.remote.telegram.messages(); !strings.Contains(got, said.reply) {
			t.Errorf("%s: %s", said.text, got)
		}
	}
}
