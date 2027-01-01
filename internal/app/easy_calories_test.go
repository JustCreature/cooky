package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) estimates(t *testing.T) {
	t.Helper()
	k.remote.gemini.eats("Döner", 215, 12, 11, 17, 1, 400)
	k.remote.gemini.eats("Roast beef", 200, 25, 11, 0)
}

// Whatever somebody has eaten is in the diary with its calories, also when neither the fridge nor the model that understood the sentence knows them.
func TestFoodWithoutValuesIsEstimated(t *testing.T) {
	k := atHome(t)
	k.estimates(t)
	values := func(of string) map[string]any {
		return map[string]any{"of": of, "kcal": 300, "protein": 22, "fat": 20, "carbs": 10}
	}
	eat := func(food, one, two string, more map[string]any) map[string]any {
		body := ate2(food, "dinner", one, two)
		for field, value := range more {
			body[field] = value
		}
		return body
	}
	k.steps(t, []step{
		{"eat", eat("Döner", "1 pcs", "half", nil), "Logged for dinner: Döner, 1 pcs for Alex, 860 kcal, and 50% for Kim, 430 kcal."},
		{"eat", eat("roast beef", "150 g", "", nil), "Logged for dinner: Roast beef, 150 g for Alex, 300 kcal."},
		// 40% of a roast was 40 g of it, because its values were those of 100 g.
		{"eat", eat("Brisket", "40%", "20%", map[string]any{"values": values("100 g")}), "422"},
		{"eat", eat("Brisket", "40%", "20%", map[string]any{"values": values("100 g"), "shared": "900 g"}), "Logged for dinner: Brisket, 40% for Alex, 1080 kcal, and 20% for Kim, 540 kcal."},
		{"eat", eat("Pie", "40%", "20%", map[string]any{"values": values("1 pcs")}), "Logged for dinner: Pie, 40% for Alex, 120 kcal, and 20% for Kim, 60 kcal."},
		{"eat", eat("Döner", "", "1 pcs", map[string]any{"values": values("100 g")}), "Changed for dinner: Döner, 1 pcs for Kim, 1200 kcal, instead of 50%."}, // the weight of one is an estimate, too
		{"eat", eat("Mystery stew", "1 portion", "", nil), "503"},
	})
	k.remote.gemini.set("", down(503)) // nobody has to ask it again: one has the calories of the last time
	k.steps(t, []step{{"eat", ate2("döner", "lunch", "1 pcs", ""), "Logged for lunch: Döner, 1 pcs for Alex, 1200 kcal."}})
}

// A slice is no whole pizza, and 60% are of a whole chicken: the weight of that is estimated in the same request as its calories.
func TestFoodIsCountedInTheWordsOfPeople(t *testing.T) {
	k := atHome(t)
	k.remote.gemini.eats("Pizza", 250, 11, 10, 30, 2, 400)
	k.remote.gemini.eats("Pizza, 1 slices", 250, 11, 10, 30, 2, 120)
	k.remote.gemini.eats("Roast chicken", 200, 25, 11, 0, 0, 300)
	k.remote.gemini.eats("Roast chicken, 1 whole", 200, 25, 11, 0, 0, 1200)
	k.remote.gemini.eats("Goulash soup", 80, 6, 4, 5, 1, 350)
	k.remote.gemini.eats("Goulash soup, 1 plate", 80, 6, 4, 5, 1, 400)
	values := func(of string, kcal int) map[string]any {
		return map[string]any{"of": of, "kcal": kcal, "protein": 5, "fat": 4, "carbs": 6}
	}
	given := func(food, one, two string, values map[string]any) map[string]any {
		body := ate2(food, "dinner", one, two)
		body["values"] = values
		return body
	}
	k.steps(t, []step{
		{"eat", ate2("Pizza", "dinner", "2 slices", "1 pizza"), "Logged for dinner: Pizza, 2 slices for Alex, 600 kcal, and 1 pizza for Kim, 1000 kcal."},
		{"eat", ate2("Roast chicken", "dinner", "60%", "40%"), "Logged for dinner: Roast chicken, 60% for Alex, 1440 kcal, and 40% for Kim, 960 kcal."},
		{"eat", given("Goulash soup", "", "1 plate", values("100 g", 100)), "Logged for dinner: Goulash soup, 1 plate for Kim, 400 kcal."},
		{"eat", given("Lentil soup", "2 bowls", "", values("1 pcs", 350)), "Logged for dinner: Lentil soup, 2 bowls for Alex, 700 kcal."},
		{"eat", given("Borscht", "1 bowl", "", values("100 g", 50)), "? How many grams of Borscht was that?"}, // nobody can estimate that bowl
	})
}

// "We made the burger, 60 to 40" is a meal, also for a model that wants to finish what nobody has started. It became an improvisation without calories.
func TestARecipeThatWasCookedWithoutTheApp(t *testing.T) {
	k := atHome(t)
	call[any](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Chips", "servings": 2, "est_total_sec": 600, "steps": []map[string]any{{"title": "Fry", "text": "", "est_timer_sec": 0}},
		"ingredients": []map[string]any{{"name": "Fries", "product_id": k.known(t, "Pommes frites").ID, "amount": 300, "unit": "g", "store_category": "frozen"}},
	})
	k.steps(t, []step{
		{"cook", map[string]any{"what": "finish", "recipe": "Chips", "meal": "dinner", "person1": "60%", "person2": "40%"}, "Logged for dinner: Chips, 60% for Alex, 259 kcal, and 40% for Kim, 173 kcal."},
		{"cook", map[string]any{"what": "finish"}, "409"},
	})
}

func TestTheAssistantAnswersInTheWrongPlace(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(does(t, "Here is what you had.", "Lunch: 100 g of tofu."))
	k.remote.telegram.receive(partnerA, "What did I eat?")
	k.waitForMessage(t, "to 101: Here is what you had. Lunch: 100 g of tofu.")
}

// "Half of each of the sausages that we have" was all of them.
func TestHalfOfWhatIsThere(t *testing.T) {
	k := atHome(t) // 500 g of falafel, without a package
	body := ate2("falafel", "lunch", "50%", "50%")
	body["shared"] = "50%"
	k.steps(t, []step{{"eat", body, "Logged for lunch: Falafel, 125 g each for Alex and Kim, 180 kcal each."}})
}

func TestOneBarOnAPhotoNeedsNoWeight(t *testing.T) {
	k := atHome(t)
	body := ate2("Chocolate bar", "snack", "50%", "50%")
	body["package"] = map[string]any{"holds": "1 pcs", "category": "pantry"}
	body["values"] = map[string]any{"of": "1 pcs", "kcal": 130, "protein": 2, "fat": 8, "carbs": 13}
	k.steps(t, []step{{"eat", body, "Logged as a snack: Chocolate bar, 50% each for Alex and Kim, 65 kcal each."}})
}

func TestOnlyTheCaloriesOfAMealAreWrong(t *testing.T) {
	k := atHome(t)
	by := func(percent string) map[string]any {
		body := ate2("falafel", "", "=", "=")
		body["kcal_by"] = percent
		return body
	}
	stays := ate2("falafel", "", "=", "=")
	stays["to_meal"] = "lunch"
	merged := ate2("falafel", "", "=", "=")
	merged["to_person"] = "person1"
	k.steps(t, []step{
		{"eat", ate2("falafel", "lunch", "200 g", "100 g"), "Logged for lunch: Falafel, 200 g for Alex, 288 kcal, and 100 g for Kim, 144 kcal."},
		{"correct_meal", stays, "Already in the diary for lunch: Falafel, 200 g for Alex, 288 kcal, and 100 g for Kim, 144 kcal."}, // once it was "changed", and it was not
		{"correct_meal", merged, "422"}, // it only wanted other calories, and everything became the meal of Alex
		{"correct_meal", by("-25%"), "Changed for lunch: Falafel, 200 g for Alex, 216 kcal, and 100 g for Kim, 108 kcal."},
		{"correct_meal", by("less"), "422"},
		{"correct_meal", ate2("falafel", "", "0", "0"), "Removed from lunch: Falafel, 200 g for Alex, and 100 g for Kim. It is back in the fridge."},
	})
	k.expectLevels(t, "nobody has eaten it", "Eier Größe M have, 10 pcs; Falafel have, 500 g; Marmorkuchen have, 500 g; Pommes frites have, 500 g; Skyr Natur (Milbona) have, 500 g; Zitronenkuchen have, 500 g")
}

// "Remove the lunch and put it back into the fridge": the app does the second part itself, and the model did it again.
func TestAMealGoesBackIntoTheFridgeOnce(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.steps(t, []step{{"eat", ate2("falafel", "lunch", "200 g", ""), "Logged for lunch: Falafel, 200 g for Alex, 288 kcal."}})
	k.operate(does(t, "", "", `correct_meal {"food":"Falafel","meal":"lunch","person1":"0"}`, `change_product {"product":"Falafel","add":"200 g"}`))
	k.remote.telegram.receive(partnerA, "Remove my lunch and put it back into the fridge")
	k.waitForMessage(t, "to 101: Removed from lunch: Falafel, 200 g for Alex. It is back in the fridge.")
	if p := k.known(t, "Falafel"); *p.Quantity != 500 {
		t.Errorf("%g g of falafel, want 500", *p.Quantity)
	}
}

// "Bread" was the protein wraps, because they are a "protein bread".
func TestAPurchaseIsNotSomethingSimilar(t *testing.T) {
	k := start(t)
	wraps := measured("Protein Wraps", "g", 320, 320)
	id := k.addProduct(t, wraps).ID
	if _, err := k.conn.ExecContext(t.Context(), "UPDATE fridge_products SET additional_info = 'wraps, tortillas, protein bread' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	buys := func(name string) map[string]any {
		return map[string]any{"bought": []map[string]any{{"name": name, "amount": ""}}}
	}
	k.steps(t, []step{
		{"shopping", map[string]any{"need": []map[string]any{{"name": "tortillas", "amount": ""}}}, "On the shopping list: Tortillas."},
		{"shopping", map[string]any{"need": []map[string]any{{"name": "protein bread", "amount": ""}}}, "Already on the shopping list: Protein bread."},
		{"shopping", buys("bread"), "Bought: Bread."}, // also when the wraps are on the list
		{"shopping", buys("tortillas"), "Bought: Tortillas."},
	})
	k.expectLevels(t, "after shopping", "Bread have; Protein Wraps have, 640 g")
}

func TestAnIngredientFromTheFridgeTakesThePlaceOfAnother(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.knowsVinegar()
	k.addProduct(t, measured("Cabbage", "g", 1000, 0))
	recipe := slaw(t, k)
	eventually(t, "the vinegar has calories", func() bool { return len(k.saved(t, recipe.ID).Nutrition.Missing) == 0 })
	k.steps(t, []step{
		{"change_product", map[string]any{"product": "vinegar"}, "Vinegar is not in the fridge, so its calories are estimated: 100 g have 20 kcal."},
		{"change_product", map[string]any{"product": "the vinegar", "kcal": 40}, "Vinegar: 100 g have 40 kcal, in all recipes."},
		{"change_product", map[string]any{"product": "caviar", "kcal": 40}, "! I cannot find caviar in the fridge."},
	})
	if kcal := k.saved(t, recipe.ID).Nutrition.Kcal; kcal != 720+12+18 {
		t.Errorf("the recipe has %.0f kcal", kcal)
	}
	k.addProduct(t, measured("Apfelessig (Hengstenberg)", "ml", 500, 500)) // 144 kcal
	change := func(item map[string]any) map[string]any {
		return map[string]any{"recipe": "Coleslaw", "ingredients": []map[string]any{item}}
	}
	twice := change(map[string]any{"name": "Apfelessig", "amount": "", "instead_of": "vinegar"})
	twice["remove"] = []string{"vinegar"} // it has just gone
	k.steps(t, []step{
		{"change_recipe", twice, "Changed in Coleslaw: 2 tbsp Apfelessig instead of Vinegar. All of it has 781 kcal."},
		{"change_recipe", change(map[string]any{"name": "pepper", "amount": "", "instead_of": "saffron"}), "404"},
		{"change_recipe", change(map[string]any{"name": "cabbage", "amount": ""}), "422"},
		{"change_recipe", change(map[string]any{"name": "Apfelessig", "amount": "2 tbsp"}), "422"}, // it was "changed", to the same
		{"change_recipe", change(map[string]any{"name": "garlic", "amount": "10 g", "instead_of": "garlic powder"}), "Changed in Coleslaw: 10 g Garlic powder instead of Garlic. All of it has 763 kcal. That is without Garlic powder, because nobody knows the calories."},
	})
	if saved := k.saved(t, recipe.ID); len(saved.Ingredients) != 4 || saved.Ingredients[1].ProductID == nil || saved.Ingredients[1].IsEstimated {
		t.Errorf("ingredients = %+v", saved.Ingredients)
	}
}

// The sorter of the voice has room for one timer, and started only the first of three.
func TestSeveralTimersAtOnceGoToTheAssistant(t *testing.T) {
	k := start(t)
	for _, words := range []string{"Create three stopwatches for 20, 25 and 30 minutes", "Timer für 20 und 25 Minuten"} {
		k.remote.gemini.when("They said: "+words, fmt.Sprintf(`{"heard":%q,"kind":"stopwatch","timer":"","minutes":20}`, words))
	}
	k.operate(does(t, "", "", `timer {"what":"stopwatch","minutes":20}`, `timer {"what":"stopwatch","minutes":25}`), plan(t, "Two timers.", 0))
	if got := k.say(t, "Create three stopwatches for 20, 25 and 30 minutes"); got != "Started: Timer 1, 20 minutes left. Started: Timer 2, 25 minutes left." {
		t.Errorf("answer = %q", got)
	}
	if got := k.say(t, "Timer für 20 und 25 Minuten"); got != "Two timers." {
		t.Errorf("answer = %q", got)
	}
	k.hears("1 minute and 30 seconds", "timer", "", 1, 30)
	if got := k.say(t, "1 minute and 30 seconds"); got != "Started: Timer 3, 1 minute 30 seconds left." {
		t.Errorf("answer = %q", got)
	}
}

func TestTimersWithoutANameHaveNumbers(t *testing.T) {
	k := start(t)
	k.hears("Three stopwatches", "stopwatch", "", 20, 0)
	k.remote.gemini.when("They said: Three stopwatches", `{"heard":"Three stopwatches","kind":"stopwatch","timer":"Stopwatch 20 minutes","minutes":20}`)
	if got := k.say(t, "Three stopwatches"); got != "Started: Timer 1, 20 minutes left." {
		t.Errorf("answer = %q", got)
	}
	control := func(what, name string, minutes int) map[string]any {
		return map[string]any{"what": what, "name": name, "minutes": minutes}
	}
	rename := control("rename", "", 25)
	rename["new_name"] = "potatoes"
	k.steps(t, []step{
		{"timer", control("stopwatch", "stopwatch", 25), "Started: Timer 2, 25 minutes left."},
		{"timer", control("stopwatch", "", 0), "Started: Timer 3. It counts until you stop it."},
		{"timer", control("start", "eggs 2", 8), "Started: Eggs 2, 8 minutes left."},
		{"timer", rename, "Timer 2 is called Potatoes now."},
		{"timer", map[string]any{"what": "rename", "name": "timer 1", "new_name": "rice"}, "Timer 1 is called Rice now."},
		{"timer", map[string]any{"what": "rename", "new_name": "rice"}, "? Which one: Rice, Potatoes, Timer 3, Eggs 2?"},
		{"timer", map[string]any{"what": "stop", "all": true}, "Stopped: Rice, 20 minutes left. Stopped: Potatoes, 25 minutes left. Stopped: Timer 3, 0 seconds. Stopped: Eggs 2, 8 minutes left."},
	})
	k.expectTimers(t, "people can read the stopwatch", "Timer 3 ⏸↑0")
	k.steps(t, []step{
		{"timer", control("stopwatch", "dough", 0), "Started: Dough. It counts until you stop it."},
		{"timer", map[string]any{"what": "remove", "all": true}, "Timer 3 is done. Dough is done."},
	})
	k.expectTimers(t, "removed", "")
}

// The assistant said that it had sent a message, and had only made a task of it.
func TestAMessageForTheOtherPerson(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.steps(t, []step{{"message", map[string]any{"to": "person2", "from": "person1", "text": "Dinner is ready!"}, "Sent to Kim: Dinner is ready!"}})
	k.waitForMessage(t, "to 102: 💬 Alex: Dinner is ready!")
	k.remote.telegram.fail(partnerB)
	k.steps(t, []step{{"message", map[string]any{"to": "person2", "text": "Hello?"}, "503"}})
}

// "I want to do a salad" was a note for a salad of last week, which was the only one with such a name.
func TestANoteIsNotAboutTheDishOfAnotherDay(t *testing.T) {
	k := start(t)
	call[any](t, k, http.MethodPost, improvisations, map[string]any{"title": "Test Easy Salad"})
	id := call[[]domain.ImprovisationSummary](t, k, http.MethodGet, improvisations, nil)[0].ID
	call[any](t, k, http.MethodPost, improvised(id, "finish"), map[string]any{})
	hears := func(text string) {
		k.remote.gemini.when("They said: "+text, fmt.Sprintf(`{"heard":%q,"kind":"note","dish":"Test Easy Salad"}`, text))
	}
	hears("The salad had cream")
	hears("I want to do a salad")
	hears("The easy salad had cream")
	k.operate(plan(t, "A new one?", 0))
	if got := k.say(t, "The salad had cream"); got != "Noted for Test Easy Salad." {
		t.Errorf("on the same day: %q", got)
	}
	k.clock.Advance(30 * time.Hour)
	if got := k.say(t, "I want to do a salad"); got != "A new one?" {
		t.Errorf("another day: %q", got)
	}
	k.clock.Advance(10 * time.Minute)
	if got := k.say(t, "The easy salad had cream"); got != "Noted for Test Easy Salad." {
		t.Errorf("another day, with its name: %q", got)
	}
}

// "I have sent your feedback", and nobody ever got it.
func TestTheModelSaysThatItHasDoneSomething(t *testing.T) {
	k := start(t)
	k.remote.gemini.when(operatorQuestion, does(t, "", "", `feedback {"text":"The timers are too small"}`))
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("The timers are too small, they should know that."), said("I have sent your feedback to them."), finished)
		if urged := gemini.hear("realtimeInput"); !strings.Contains(urged, "nothing has happened") || !strings.Contains(urged, "too small") {
			t.Errorf("urged = %s", urged)
		}
		gemini.send(`{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"app","text":"Feedback: the timers are too small"}}]}}`)
		gemini.hear("toolResponse")
		gemini.send(said("I have stored it."), finished, goodbye) // this time it is true
	})
	conn, _ := k.converse(t, false, k.URL)
	happenings(t, conn)
	if all := call[[]domain.Feedback](t, k, http.MethodGet, "/api/feedback", nil); len(all) != 1 {
		t.Errorf("feedback = %+v", all)
	}
}
