package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// act does something like the assistant, and returns what people hear about it. A question begins with "?", and everything else that was not done with "!".
func (k kitchen) act(t *testing.T, name string, body map[string]any) string {
	t.Helper()
	status, raw := k.send(t, http.MethodPost, "/api/actions/"+name, body)
	if status != http.StatusOK {
		return fmt.Sprintf("%d", status)
	}
	var outcome domain.Outcome
	if err := json.Unmarshal(raw, &outcome); err != nil {
		t.Fatal(err)
	}
	switch {
	case outcome.Done:
		return outcome.Text + outcome.Facts
	case strings.HasSuffix(outcome.Text, "?"):
		return "? " + outcome.Text
	}
	return "! " + outcome.Text
}

// step is an action with its result.
type step struct {
	action string
	body   map[string]any
	want   string
}

func (k kitchen) steps(t *testing.T, steps []step) {
	t.Helper()
	for i, s := range steps {
		if got := k.act(t, s.action, s.body); got != s.want {
			t.Errorf("step %d, %s %v:\n%s\nwant\n%s", i+1, s.action, s.body, got, s.want)
		}
	}
}

// atHome is a kitchen with Alex and Kim, and with some food.
func atHome(t *testing.T) kitchen {
	t.Helper()
	k := start(t)
	k.names(t)
	for name, info := range map[string]string{"Skyr Natur (Milbona)": "skyr, plain yoghurt", "Zitronenkuchen": "lemon cake, cake", "Marmorkuchen": "marble cake, cake", "Pommes frites": "french fries, chips", "Falafel": ""} {
		p := k.addProduct(t, measured(name, "g", 500, 1000))
		if info != "" {
			k.explain(t, p.ID, info)
		}
	}
	k.addProduct(t, measured("Eier Größe M", "pcs", 10, 10))
	return k
}

func ate2(food, meal, person1, person2 string, more ...string) map[string]any {
	body := map[string]any{"food": food}
	if meal != "" {
		body["meal"] = meal
	}
	if person1 != "" {
		body["person1"] = person1
	}
	if person2 != "" {
		body["person2"] = person2
	}
	for i := 0; i+1 < len(more); i += 2 {
		body[more[i]] = more[i+1]
	}
	return body
}

func TestEating(t *testing.T) {
	k := atHome(t)
	k.steps(t, []step{
		{"eat", ate2("skyr", "breakfast", "100 g", "100 g"), "Logged for breakfast: Skyr Natur (Milbona), 100 g each for Alex and Kim, 144 kcal each."},
		{"eat", ate2("Skyr Natur (Milbona)", "breakfast", "100 g", "100g"), "Already in the diary for breakfast: Skyr Natur (Milbona), 100 g each for Alex and Kim, 144 kcal each."},
		{"eat", ate2("french fries", "dinner", "50 g", "30"), "Logged for dinner: Pommes frites, 50 g for Alex, 72 kcal, and 30 g for Kim, 43 kcal."},
		{"eat", ate2("Pommes frites = french fries, chips", "dinner", "", "50 g"), "Changed for dinner: Pommes frites, 50 g for Kim, 72 kcal, instead of 30 g."},
		{"eat", ate2("Eier", "lunch", "", "2 pcs"), "Logged for lunch: Eier Größe M, 2 pcs (120 g) for Kim, 173 kcal."},
		{"eat", ate2("cake", "snack", "80 g", ""), "? Which one do you mean: Marmorkuchen or Zitronenkuchen?"},
		{"eat", ate2("lemon cake", "snack", "?", ""), "? How much of Zitronenkuchen did Alex have?"},
		{"eat", ate2("lemon cake", "snack", "", ""), "? Who has eaten it, and how much?"},
		{"eat", ate2("falafel", "lunch", "2 pcs", ""), "? How many grams does one piece of Falafel weigh?"},
		{"eat", ate2("falafel", "lunch", "2 pcs", "", "piece", "20 g"), "Logged for lunch: Falafel, 2 pcs (40 g) for Alex, 58 kcal."},
		{"eat", ate2("skyr", "breakfast", "100 g", "100 g", "date", "2026-12-26"), "! That day has not come yet, so nothing is in the diary."},
		{"eat", ate2("Döner", "lunch", "", "1 pcs"), "503"}, // nobody can estimate it now
		{"eat", ate2("skyr", "snack", "9 pack", ""), "422"}, // nobody eats 9 kg
	})
	second := ate2("skyr", "breakfast", "150 g", "0") // Kim had none of that
	second["again"] = true
	k.steps(t, []step{{"eat", second, "Logged for breakfast: Skyr Natur (Milbona), 150 g for Alex, 216 kcal."}})
	k.expectLevels(t, "eaten once", "Eier Größe M have, 8 pcs; Falafel have, 460 g; Marmorkuchen have, 500 g; Pommes frites have, 400 g; Skyr Natur (Milbona) low, 150 g; Zitronenkuchen have, 500 g")
	k.steps(t, []step{
		{"eat", ate2("skyr", "breakfast", "200 g", ""), "Changed for breakfast: Skyr Natur (Milbona), 200 g for Alex, 288 kcal, instead of 100 g + 150 g."},
		{"eat", ate2("skyr", "breakfast", "0", "nothing"), "Removed from breakfast: Skyr Natur (Milbona), 200 g for Alex, and 100 g for Kim. It is back in the fridge."},
	})
	k.expectLevels(t, "no skyr", "Eier Größe M have, 8 pcs; Falafel have, 460 g; Marmorkuchen have, 500 g; Pommes frites have, 400 g; Skyr Natur (Milbona) have, 500 g; Zitronenkuchen have, 500 g")
}

// 40% each, and then "no, Alex had 60%": the second time, that was 60% of the 100 g that were left.
func TestAPercentageStaysAboutTheSameWhole(t *testing.T) {
	k := atHome(t)
	const skyr, fries = "Skyr Natur (Milbona)", "Pommes frites"
	k.steps(t, []step{
		{"eat", ate2("skyr", "lunch", "40%", "40%"), "Logged for lunch: " + skyr + ", 200 g each for Alex and Kim, 288 kcal each."},
		{"eat", ate2("skyr", "lunch", "60%", "40%"), "Changed for lunch: " + skyr + ", 300 g for Alex, 432 kcal, instead of 200 g. Already in the diary for lunch: " + skyr + ", 200 g for Kim, 288 kcal."},
		{"correct_meal", ate2("skyr", "", "50%", "20%"), "Changed for lunch: " + skyr + ", 250 g for Alex, 360 kcal, instead of 300 g, and 100 g for Kim, 144 kcal, instead of 200 g."},
		{"eat", ate2("french fries", "dinner", "50%", ""), "Logged for dinner: " + fries + ", 250 g for Alex, 360 kcal."},
		{"eat", ate2("french fries", "dinner", "", "50%"), "Logged for dinner: " + fries + ", 250 g for Kim, 360 kcal."}, // and not half of the rest
		{"eat", ate2("french fries", "dinner", "70%", "30%"), "Changed for dinner: " + fries + ", 350 g for Alex, 504 kcal, instead of 250 g, and 150 g for Kim, 216 kcal, instead of 250 g."},
		{"correct_meal", ate2("french fries", "", "80%", "20%"), "Changed for dinner: " + fries + ", 400 g for Alex, 576 kcal, instead of 350 g, and 100 g for Kim, 144 kcal, instead of 150 g."},
		{"eat", ate2("skyr", "snack", "100%", ""), "Logged as a snack: " + skyr + ", 150 g for Alex, 216 kcal."}, // at another meal, there was only the rest
	})
	k.expectLevels(t, "as if they had said it at once", "Eier Größe M have, 10 pcs; Falafel have, 500 g; Marmorkuchen have, 500 g; Pommes frites out; Skyr Natur (Milbona) out; Zitronenkuchen have, 500 g")
}

// What they often eat decides what a word means.
func TestHabitsDecideWhichFoodIsMeant(t *testing.T) {
	k := atHome(t)
	for _, date := range []string{"2026-12-20", "2026-12-21"} {
		k.log(t, map[string]any{"product_id": k.known(t, "Marmorkuchen").ID, "amount": 50, "date": date})
	}
	k.steps(t, []step{{"eat", ate2("cake", "snack", "80 g", ""), "Logged as a snack: Marmorkuchen, 80 g for Alex, 115 kcal."}})
}

func TestEatingWhatTheFridgeDoesNotKnow(t *testing.T) {
	k := atHome(t)
	values := func(of string, kcal int, more ...any) map[string]any {
		v := map[string]any{"of": of, "kcal": kcal, "protein": 10, "fat": 20, "carbs": 60}
		for i := 0; i+1 < len(more); i += 2 {
			v[more[i].(string)] = more[i+1]
		}
		return v
	}
	eat := func(food, person1, person2 string, values map[string]any, more ...string) map[string]any {
		body := ate2(food, "dinner", person1, person2, more...)
		body["values"] = values
		return body
	}
	outside := eat("fries", "100%", "", values("1 pcs", 400))
	outside["elsewhere"] = true
	k.steps(t, []step{
		{"eat", eat("döner", "50%", "50%", values("1 pcs", 700)), "Logged for dinner: Döner, 50% each for Alex and Kim, 350 kcal each."},
		{"eat", eat("Döner", "half", "50 %", values("1 pcs", 750)), "Already in the diary for dinner: Döner, 50% each for Alex and Kim, 350 kcal each."}, // another estimate is no news
		{"eat", eat("Döner", "70%", "30%", values("1 pcs", 700)), "Changed for dinner: Döner, 70% for Alex, 490 kcal, instead of 50%, and 30% for Kim, 210 kcal, instead of 50%."},
		{"eat", eat("Döner", "90%", "", values("1 pcs", 20000)), "422"}, // and nothing is gone
		{"eat", eat("Döner", "70%", "", values("1 pcs", 700)), "Already in the diary for dinner: Döner, 70% for Alex, 490 kcal."},
		{"eat", eat("Beer", "500 ml", "1 l", values("500 ml", 215)), "Logged for dinner: Beer, 500 ml for Alex, 215 kcal, and 1000 ml for Kim, 430 kcal."},
		{"eat", eat("Croissant", "2", "", values("1 pcs", 230)), "Logged for dinner: Croissant, 2 for Alex, 460 kcal."},
		{"eat", eat("Soup", "1 pcs", "", values("100 g", 60)), "? How many grams of Soup was that?"},
		{"eat", eat("french fries", "100 g", "", values("1 pcs", 400)), "Logged for dinner: Pommes frites, 100 g for Alex, 144 kcal."}, // the fridge has them
		{"eat", outside, "Logged for dinner: Fries, 100% for Alex, 400 kcal."},
	})
	if e := k.entries(t); e[0].Source != "estimate" || sure(e[0].Origin) != 60 {
		t.Errorf("the döner = %+v", e[0].Origin)
	}

	// Food from a package is in the fridge afterwards, with the rest of it.
	table := eat("Cookies", "50%", "50%", values("100 g", 500, "source", "label", "confidence", 90))
	table["package"] = map[string]any{"holds": "300 g", "category": "bakery"}
	third := eat("Cookies", "100 g", "", values("100 g", 500, "source", "label", "confidence", 90))
	miso := ate2("Miso", "snack", "10 g", "")
	miso["package"] = map[string]any{"barcode": misoCode}
	k.steps(t, []step{
		{"eat", table, "Logged for dinner: Cookies, 150 g each for Alex and Kim, 750 kcal each. The fridge says now: out."},
		{"eat", third, "Changed for dinner: Cookies, 100 g for Alex, 500 kcal, instead of 150 g."},
		{"eat", miso, "Logged as a snack: Miso, 10 g for Alex, 20 kcal. The fridge says now: have, 290 g."},
	})
	if p := k.known(t, "Cookies"); p.Source != "label" || p.Kcal != 500 || p.Category != "bakery" || *p.Quantity != 50 {
		t.Errorf("cookies = %+v", p)
	}
}

func TestEatingARecipe(t *testing.T) {
	k := atHome(t)
	fries, eggs := k.known(t, "Pommes frites").ID, k.known(t, "Eier Größe M").ID
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Egg and Chips", "servings": 2, "est_total_sec": 600, "steps": []map[string]any{{"title": "Fry", "text": "", "est_timer_sec": 0}},
		"ingredients": []map[string]any{
			{"name": "Fries", "product_id": fries, "amount": 300, "unit": "g", "store_category": "frozen"},
			{"name": "Eggs", "product_id": eggs, "amount": 2, "unit": "pcs", "store_category": "protein"},
			{"name": "Pickles", "amount": 50, "unit": "g", "store_category": "pantry"},
		},
	})
	without := " That is without Pickles, because nobody knows the calories."
	k.steps(t, []step{
		{"eat", ate2("egg and chips", "dinner", "50%", "1 portion"), "Logged for dinner: Egg and Chips, 50% each for Alex and Kim, 302 kcal each." + without},
		{"eat", ate2("Egg and Chips", "dinner", "60%", "the rest"), "Changed for dinner: Egg and Chips, 60% for Alex, 363 kcal, instead of 50%, and 40% for Kim, 242 kcal, instead of 50%." + without},
		{"correct_meal", ate2("Egg and Chips", "", "50%", "=", "part", "all of it"), "Changed for dinner: Egg and Chips, 50% for Alex, 302 kcal, instead of 60%." + without}, // that is no ingredient
		{"correct_meal", ate2("Egg and Chips", "", "60%", "=", "part", "0"), "Changed for dinner: Egg and Chips, 60% for Alex, 363 kcal, instead of 50%." + without},
		{"eat", ate2("Egg and Chips", "dinner", "200 g", ""), "? What part of all of Egg and Chips did Alex have, in percent?"},
		{"correct_meal", ate2("Egg and Chips", "", "", "", "part", "fries", "part_amount", "200 g"), "Changed for dinner: Egg and Chips with 200 g of Pommes frites, 60% for Alex, 276 kcal, and 40% for Kim, 184 kcal." + without},
		{"correct_meal", ate2("Egg and Chips", "", "0", "", "part", "fries", "part_amount", "150 g"), "422"},                                                                                       // is that all of it, or what somebody had?
		{"correct_meal", ate2("Egg and Chips", "", "=", "0", "part", "fries", "part_amount", "120 g"), "Changed for dinner: Egg and Chips without Pommes frites, 40% for Kim, 69 kcal." + without}, // what Alex had
		{"correct_meal", ate2("chip", "", "0", ""), "? Which one do you mean: Egg and Chips or only the Pommes frites in it?"},
		{"correct_meal", ate2("french fries", "", "0", ""), "Changed for dinner: Egg and Chips without Pommes frites, 60% for Alex, 104 kcal." + without}, // a part of the dinner
		{"correct_meal", ate2("Egg and Chips", "", "", "", "part", "lemon cake", "part_amount", "100 g"), "Changed for dinner: Egg and Chips with 100 g of Zitronenkuchen, 60% for Alex, 190 kcal, and 40% for Kim, 127 kcal." + without},
		{"correct_meal", ate2("Egg and Chips", "", "", "", "part", "cheddar", "part_amount", "0"), "There is no cheddar in Egg and Chips."},
		{"correct_meal", ate2("Egg and Chips", "", "", "", "part", "Eier", "part_amount", "0 g"), "Changed for dinner: Egg and Chips without Eier Größe M, 60% for Alex, 86 kcal, and 40% for Kim, 58 kcal." + without},
		{"correct_meal", ate2("Egg and Chips", "", "0", "40 g", "part", "lemon cake", "part_amount", "100 g"), "Changed for dinner: Egg and Chips without Zitronenkuchen, 60% for Alex, 0 kcal." + without}, // 40 g is a normal portion for Kim
		{"eat", ate2("Egg and Chips", "dinner", "0", "0"), "Removed from dinner: Egg and Chips, 60% for Alex, and 40% for Kim. It is back in the fridge."},
		{"eat", ate2("Egg and Chips", "dinner", "50%", "50%"), "Logged for dinner: Egg and Chips, 50% each for Alex and Kim, 302 kcal each." + without}, // as the recipe says
	})
	if saved := k.saved(t, recipe.ID); len(saved.Ingredients) != 3 || saved.Ingredients[0].Amount != 300 {
		t.Errorf("the recipe has changed: %+v", saved.Ingredients)
	}
	k.expectLevels(t, "one dinner", "Eier Größe M have, 8 pcs; Falafel have, 500 g; Marmorkuchen have, 500 g; Pommes frites low, 200 g; Skyr Natur (Milbona) have, 500 g; Zitronenkuchen have, 500 g")
}

func TestCorrectingTheDiary(t *testing.T) {
	k := atHome(t)
	k.log(t, map[string]any{"product_id": k.known(t, "Falafel").ID, "amount": 100, "date": "2026-12-24", "meal": "dinner"})
	k.steps(t, []step{
		{"correct_meal", ate2("falafel", "", "50 g", "=", "part", "falafel"), "Changed for dinner yesterday: Falafel, 50 g for Alex, 72 kcal, instead of 100 g."},
		{"eat", ate2("skyr", "lunch", "", "100 g"), "Logged for lunch: Skyr Natur (Milbona), 100 g for Kim, 144 kcal."},
		{"correct_meal", ate2("skyr", "", "", "", "to_person", "person1"), "Changed for lunch: Skyr Natur (Milbona), 100 g for Alex, 144 kcal."},
		{"correct_meal", ate2("skyr", "", "", "", "to_person", "person1"), "Already in the diary for lunch: Skyr Natur (Milbona), 100 g for Alex, 144 kcal."},
		{"correct_meal", ate2("Skyr", "", "50 g", "", "part", "Skyr Natur (Milbona)"), "Changed for lunch: Skyr Natur (Milbona), 50 g for Alex, 72 kcal, instead of 100 g."},
		{"correct_meal", ate2("Skyr", "", "=", "0", "to_meal", "snack"), "Changed as a snack: Skyr Natur (Milbona), 50 g for Alex, 72 kcal."},
		{"correct_meal", ate2("Skyr", "", "", "20 g"), "422"}, // Kim had none, so that is new, or about somebody else
		{"correct_meal", ate2("Skyr", "", "", "0"), "! The diary has no Skyr for Kim."},
		{"correct_meal", ate2("the pizza", "", "20 g", ""), "404"},
		{"correct_meal", ate2("Skyr", "lunch", "0", "60 g"), "Changed as a snack: Skyr Natur (Milbona), 60 g for Kim, 86 kcal, instead of 50 g."}, // it was Kim, and not at lunch
		{"correct_meal", ate2("Skyr", "", "50 g", "", "to_person", "person1"), "Changed as a snack: Skyr Natur (Milbona), 50 g for Alex, 72 kcal, instead of 60 g."},
		{"correct_meal", ate2("skyr", "", "", ""), "422"},
		{"correct_meal", ate2("skyr", "", "", "", "to_food", "lemon cake"), "Removed from the snacks: Skyr Natur (Milbona), 50 g for Alex. It is back in the fridge. Logged as a snack: Zitronenkuchen, 50 g for Alex, 72 kcal."},
		{"eat", ate2("lemon cake", "lunch", "50 g", "50 g"), "Logged for lunch: Zitronenkuchen, 50 g each for Alex and Kim, 72 kcal each."},
		{"correct_meal", ate2("lemon cake", "lunch", "20 g", "0"), "Changed for lunch: Zitronenkuchen, 20 g for Alex, 29 kcal, instead of 50 g. Kim is still in the diary with 50 g. Shall I remove that as well?"},
		{"correct_meal", ate2("lemon cake", "lunch", "", "0"), "Removed from lunch: Zitronenkuchen, 50 g for Kim. It is back in the fridge."}, // "yes"
		{"eat", ate2("lemon cake", "lunch", "", "50 g"), "Logged for lunch: Zitronenkuchen, 50 g for Kim, 72 kcal."},
		{"correct_meal", ate2("lemon cake", "lunch", "50 g", "="), "Changed for lunch: Zitronenkuchen, 50 g for Alex, 72 kcal, instead of 20 g."},
		{"correct_meal", ate2("cake", "", "0", ""), "? Which one do you mean: snack or lunch?"},
		{"correct_meal", ate2("cake", "snack", "0", ""), "Removed from the snacks: Zitronenkuchen, 50 g for Alex. It is back in the fridge."},
	})
	kcal := ate2("cake", "lunch", "", "")
	kcal["kcal"], kcal["person2"] = 100, "50 g"
	k.steps(t, []step{{"correct_meal", kcal, "Changed for lunch: Zitronenkuchen, 50 g for Kim, 100 kcal."}})
	k.expectLevels(t, "the fridge follows", "Eier Größe M have, 10 pcs; Falafel have, 450 g; Marmorkuchen have, 500 g; Pommes frites have, 500 g; Skyr Natur (Milbona) have, 500 g; Zitronenkuchen have, 400 g")
}

// "It was oat milk": 200 ml stay 200 ml, and two buns stay two, also when they are smaller. Of two portions, only the last one was there afterwards.
func TestItWasOtherFood(t *testing.T) {
	k := atHome(t)
	for _, name := range []string{"Milk", "Oat drink"} {
		k.addProduct(t, measured(name, "ml", 1000, 1000))
	}
	for name, weight := range map[string]float64{"Brioche": 75, "Wholemeal buns": 50} {
		body := measured(name, "pcs", 6, 6)
		body["grams_per_piece"] = weight
		k.addProduct(t, body)
	}
	second := ate2("brioche", "lunch", "", "1 pcs")
	second["again"] = true
	k.steps(t, []step{
		{"eat", ate2("milk", "breakfast", "200 ml", ""), "Logged for breakfast: Milk, 200 ml for Alex, 288 kcal."},
		{"correct_meal", ate2("milk", "", "", "", "to_food", "oat drink"), "Removed from breakfast: Milk, 200 ml for Alex. It is back in the fridge. Logged for breakfast: Oat drink, 200 ml for Alex, 288 kcal."},
		{"eat", ate2("brioche", "lunch", "2 pcs", "1 pcs"), "Logged for lunch: Brioche, 2 pcs (150 g) for Alex, 216 kcal, and 1 pcs (75 g) for Kim, 108 kcal."},
		{"eat", second, "Logged for lunch: Brioche, 1 pcs (75 g) for Kim, 108 kcal."},
		{"correct_meal", ate2("brioche", "", "", "", "to_food", "wholemeal buns"), "Removed from lunch: Brioche, 2 pcs (150 g) for Alex, and 1 pcs (75 g) for Kim, and 1 pcs (75 g) for Kim. It is back in the fridge. Logged for lunch: Wholemeal buns, 2 pcs (100 g) each for Alex and Kim, 144 kcal each."},
		{"correct_meal", ate2("wholemeal buns", "", "", "3 pcs", "to_food", "skyr"), "? How many grams does one piece of Skyr Natur (Milbona) weigh?"},
		{"correct_meal", ate2("wholemeal buns", "", "", "", "to_food", "skyr"), "Removed from lunch: Wholemeal buns, 2 pcs (100 g) each for Alex and Kim. It is back in the fridge. Logged for lunch: Skyr Natur (Milbona), 100 g each for Alex and Kim, 144 kcal each."},
	})
	k.expectLevels(t, "the fridge follows", "Brioche have, 6 pcs; Eier Größe M have, 10 pcs; Falafel have, 500 g; Marmorkuchen have, 500 g; Milk have, 1 l; Oat drink have, 800 ml; Pommes frites have, 500 g; Skyr Natur (Milbona) have, 300 g; Wholemeal buns have, 6 pcs; Zitronenkuchen have, 500 g")
}

func TestChangingTheFridgeAndTheShoppingList(t *testing.T) {
	k := atHome(t)
	k.need(t, "Butter", "Milk")
	names := func(names ...string) []map[string]any {
		var all []map[string]any
		for _, name := range names {
			all = append(all, map[string]any{"name": name, "amount": ""})
		}
		return all
	}
	fridge := func(product string, more ...any) map[string]any {
		body := map[string]any{"product": product}
		for i := 0; i+1 < len(more); i += 2 {
			body[more[i].(string)] = more[i+1]
		}
		return body
	}
	k.steps(t, []step{
		{"change_product", fridge("skyr", "add", "1 pack"), "Skyr Natur (Milbona): now have, 1.5 kg."},
		{"change_product", fridge("skyr", "left", "200 g"), "Skyr Natur (Milbona): now have, 200 g."},
		{"change_product", fridge("skyr", "left", "low"), "Skyr Natur (Milbona): now low, 200 g."},
		{"change_product", fridge("skyr", "kcal", 160), "Skyr Natur (Milbona): 100 g have 160 kcal, 15 g protein, 8 g fat and 2 g carbs."},
		{"change_product", fridge("Falafel", "left", "3 pcs"), "? How many grams does one piece of Falafel weigh?"},
		{"change_product", fridge("Falafel", "left", "2 pack", "package", "4 pcs, 100 g"), "Falafel: now have, 200 g, one package has 100 g, 4 pcs."},
		{"change_product", fridge("Falafel", "name", "Falafel Bällchen"), "Falafel Bällchen: that is the new name."},
		{"change_product", fridge("cake", "left", "0"), "? Which one do you mean: Marmorkuchen or Zitronenkuchen?"},
		{"change_product", fridge("Oat cookies", "add", "200 g"), "New in the fridge: Oat cookies, have, 200 g."},
		{"change_product", fridge("Pizza", "left", ""), "! I cannot find Pizza in the fridge."},
		{"change_product", fridge("marble cake", "delete", true), "? Everything that the app knows about Marmorkuchen would be gone. Shall I really delete it?"},
		{"change_product", fridge("marble cake", "delete", true, "confirmed", fmt.Sprintf("delete product %d", k.known(t, "Marmorkuchen").ID)), "Deleted: Marmorkuchen."},
		{"shopping", map[string]any{"need": []map[string]any{{"name": "oat milk", "amount": "2 l"}, {"name": "skyr", "amount": ""}}, "bought": names("butter")}, "On the shopping list: Oat milk, Skyr. Bought: Butter."},
		{"shopping", map[string]any{"need": []map[string]any{{"name": "the oat milk", "amount": "1 l"}, {"name": "skyr", "amount": ""}}}, "Already on the shopping list: The oat milk, Skyr."},
		{"shopping", map[string]any{"need": []map[string]any{{"name": "oat milk", "amount": "3 l"}}}, "On the shopping list: Oat milk."},
		{"shopping", map[string]any{"bought": names("lemon cake")}, "Bought: Zitronenkuchen."},
		{"shopping", map[string]any{"out": []string{"eier"}, "remove": []string{"oat milk"}}, "On the shopping list: Eier. Fridge: Eier Größe M: out. Off the shopping list: oat milk."},
		{"shopping", map[string]any{"remove": []string{"caviar"}}, "! caviar is not on the shopping list."},
	})
	k.expectLevels(t, "at the end", "Butter have; Eier Größe M out; Falafel Bällchen have, 200 g; Oat cookies have, 200 g; Pommes frites have, 500 g; Skyr Natur (Milbona) low, 200 g; Zitronenkuchen have, 1.5 kg")
	var open []string
	for _, i := range k.shopping(t) {
		if !i.IsBought && i.Name != "Milk" {
			open = append(open, i.Name)
			if i.Name == "Skyr" && i.ProductID == nil {
				t.Error("nobody knows which product the skyr is")
			}
		}
	}
	if got := strings.Join(open, ", "); got != "Eier, Skyr" && got != "Skyr, Eier" {
		t.Errorf("list = %s", got)
	}
}

func TestTimersTasksAndFeedbackByAction(t *testing.T) {
	k := atHome(t)
	k.speak(t, "de")
	k.steps(t, []step{
		{"timer", map[string]any{"what": "start", "name": "Eier", "minutes": 10}, "Gestartet: Eier, noch 10 Minuten."},
		{"timer", map[string]any{"what": "start", "name": "Tee", "minutes": 3}, "Gestartet: Tee, noch 3 Minuten."},
		{"timer", map[string]any{"what": "add", "name": "Tee", "minutes": -1}, "Tee: noch 2 Minuten."},
		{"timer", map[string]any{"what": "stop", "minutes": 10}, "Gestoppt: Eier, noch 10 Minuten."},
		{"timer", map[string]any{"what": "stop", "all": true}, "Gestoppt: Tee, noch 2 Minuten."},
		{"timer", map[string]any{"what": "start"}, "? Wie lange soll der Timer laufen?"},
		{"task", map[string]any{"title": "Basilikum gießen"}, "Auf der Aufgabenliste: Basilikum gießen"},
		{"task", map[string]any{"title": "Basilikum", "done": true}, "Basilikum gießen ist fertig."},
		{"task", map[string]any{"title": "Basilikum", "remove": true}, "! Es gibt keine Aufgabe Basilikum."},
		{"feedback", map[string]any{"text": "Die Zahlen sind zu klein"}, "Gespeichert, danke."},
		{"eat", ate2("Eier", "breakfast", "2", "1"), "Eingetragen zum Frühstück: Eier Größe M, 2 pcs (120 g) für Alex, 173 kcal und 1 pcs (60 g) für Kim, 86 kcal."},
	})
	if got := k.collected(t); !strings.Contains(got, "Die Zahlen sind zu klein") {
		t.Errorf("feedback = %q", got)
	}
}

func TestLookingThingsUp(t *testing.T) {
	k := atHome(t)
	call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.log(t, map[string]any{"product_id": k.known(t, "Falafel").ID, "amount": 100, "date": "2026-12-20"})
	for _, l := range []struct {
		body  map[string]any
		wants []string
	}{
		{map[string]any{"what": "day", "date": "2026-12-20"}, []string{"Diary of Sunday, 2026-12-20", "lunch | Alex | Falafel | 100 g | 144 kcal", "Kim in all: 0 kcal"}},
		{map[string]any{"what": "days", "date": "2026-12-01"}, []string{"2026-12-20 | Alex | 144 kcal", "On average, Alex had 144 kcal"}},
		{map[string]any{"what": "recipe", "name": "ramen"}, []string{"Spicy Miso Ramen", "2. Simmer broth: Add stock and miso."}},
		{map[string]any{"what": "product", "name": "lemon cake"}, []string{"Zitronenkuchen = lemon cake, cake | have, 500 g | 1 pack 1 kg | 144 kcal", "values from manual"}},
	} {
		got := k.act(t, "look_up", l.body)
		for _, want := range l.wants {
			if !strings.Contains(got, want) {
				t.Errorf("%v: no %q in\n%s", l.body, want, got)
			}
		}
	}
	if got := k.act(t, "look_up", map[string]any{"what": "recipe", "name": "goulash"}); got != "404" {
		t.Errorf("a recipe that nobody has = %s", got)
	}
}

// does is an answer of Gemini with actions, such as `eat {"food":"skyr"}`.
func does(t *testing.T, reply, rest string, actions ...string) string {
	t.Helper()
	list := []map[string]any{}
	for _, a := range actions {
		name, body, _ := strings.Cut(a, " ")
		fields := map[string]any{}
		if err := json.Unmarshal([]byte(body), &fields); err != nil {
			t.Fatal(err)
		}
		fields["do"] = name
		list = append(list, fields)
	}
	out, err := json.Marshal(map[string]any{"actions": list, "read_messages": 0, "reply": reply, "rest": rest})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// asks is a kitchen where every sentence goes to the assistant.
func (k kitchen) asks(t *testing.T, talk ...[3]string) {
	t.Helper()
	var plans []string
	for _, turn := range talk {
		if turn[1] != "" {
			plans = append(plans, strings.Split(turn[1], "\n")...)
		}
		k.hears(turn[0], "app", "", 0, 0)
	}
	k.operate(plans...)
	for _, turn := range talk {
		if got := k.say(t, turn[0]); got != turn[2] {
			t.Errorf("%q:\n%s\nwant\n%s", turn[0], got, turn[2])
		}
	}
}

// everything is what Gemini was asked until now.
func (k kitchen) everything() string {
	k.remote.gemini.mu.Lock()
	defer k.remote.gemini.mu.Unlock()
	return strings.ReplaceAll(strings.Join(k.remote.gemini.all, "\n"), `\`, "")
}

// "No, 100 g" is about what came last, also when the app has said the same about something before.
func TestTheSameReplyTwice(t *testing.T) {
	k := atHome(t)
	const again = "Already in the diary for lunch: Skyr Natur (Milbona), 100 g for Alex, 144 kcal."
	k.asks(t,
		[3]string{"Alex had 100 g of skyr", does(t, "", "", `eat {"food":"skyr","meal":"lunch","person1":"100 g"}`), "Logged for lunch: Skyr Natur (Milbona), 100 g for Alex, 144 kcal."},
		[3]string{"It was 100 g", does(t, "", "", `eat {"food":"skyr","meal":"lunch","person1":"100 g","date":"2026-12-25"}`), again},
		[3]string{"Really, 100 g of it", does(t, "", "", `eat {"food":"Skyr Natur (Milbona)","meal":"lunch","person1":"100 g"}`), again},
		[3]string{"Is that all?", does(t, "Yes.", ""), "Yes."},
	)
	asked := k.everything()
	asked = asked[strings.LastIndex(asked, "The conversation until now:"):]
	first, second := strings.Index(asked, `"date":"2026-12-25"`), strings.Index(asked, `"food":"Skyr Natur (Milbona)"`)
	if first < 0 || second < first || strings.Count(asked, "  did: ") != 3 {
		t.Errorf("every reply needs what was done for it:\n%s", asked)
	}
}

func TestTheAssistantActs(t *testing.T) {
	k := atHome(t)
	k.asks(t,
		// The app says what was done, and not the model, which does not know that yet.
		[3]string{"We both had 100 g of skyr", does(t, "I have added 500 g!", "", `eat {"food":"skyr","meal":"breakfast","person1":"100 g","person2":"100 g"}`), "Logged for breakfast: Skyr Natur (Milbona), 100 g each for Alex and Kim, 144 kcal each."},
		[3]string{"Alex had cake, 50 g, and is there any milk?", does(t, "", "There is no milk at home.", `eat {"food":"cake","meal":"snack","person1":"50 g"}`), "There is no milk at home. Which one do you mean: Marmorkuchen or Zitronenkuchen?"},
		// The answer to a question is complete with what was said before.
		[3]string{"The lemon one", does(t, "", "", `eat {"food":"lemon cake","meal":"snack","person1":"50 g"}`), "Logged as a snack: Zitronenkuchen, 50 g for Alex, 72 kcal."},
		// Twice in one answer is once.
		[3]string{"One more pack of falafel", does(t, "", "", `change_product {"product":"falafel","add":"1 pack"}`, `change_product {"product":"falafel","add":"1 pack"}`), "Falafel: now have, 1.5 kg."},
		// What is refused goes back to the model, and what it looks up as well.
		[3]string{"Alex had a döner. How much is that today?", does(t, "", "", `eat {"food":"Döner","meal":"lunch","person1":"100%"}`, `look_up {"what":"day"}`) + "\n" +
			does(t, "", "", `eat {"food":"Döner","meal":"lunch","person1":"100%","values":{"of":"1 pcs","kcal":700,"protein":40,"fat":30,"carbs":60}}`, `look_up {"what":"day","date":"2026-12-25"}`) + "\n" +
			does(t, "That makes 916 kcal.", ""), "Logged for lunch: Döner, 100% for Alex, 700 kcal. That makes 916 kcal."},
		// Something that depends on the food before waits for the answer.
		[3]string{"I had two falafel, and 300 g are left", does(t, "", "", `eat {"food":"falafel","meal":"dinner","person1":"2 pcs"}`, `change_product {"product":"falafel","left":"300 g"}`), "How many grams does one piece of Falafel weigh?"},
		[3]string{"20 grams", does(t, "", "", `eat {"food":"falafel","meal":"dinner","person1":"2 pcs","piece":"20 g"}`, `change_product {"product":"falafel","left":"300 g"}`), "Logged for dinner: Falafel, 2 pcs (40 g) for Alex, 58 kcal. Falafel: now have, 300 g."},
		// Nothing is deleted without a yes, and only what they have been asked.
		[3]string{"Forget the marble cake", does(t, "", "", `change_product {"product":"marble cake","delete":true}`), "Everything that the app knows about Marmorkuchen would be gone. Shall I really delete it?"},
		[3]string{"Yes", does(t, "", "", `change_product {"product":"Marmorkuchen","delete":true}`), "Deleted: Marmorkuchen."},
		[3]string{"And the fries", does(t, "", "", `change_product {"product":"Pommes frites","delete":true}`), "Everything that the app knows about Pommes frites would be gone. Shall I really delete it?"},
	)
	k.expectLevels(t, "after that", "Eier Größe M have, 10 pcs; Falafel have, 300 g; Pommes frites have, 500 g; Skyr Natur (Milbona) have, 300 g; Zitronenkuchen have, 450 g")
	seen := k.everything()
	for _, want := range []string{
		`did: asked about: eat {"food":"falafel","meal":"dinner","person1":"2 pcs"}`, "you: How many grams does one piece of Falafel weigh?", // it knows what it has asked for
		`did: not done yet: change_product {"left":"300 g","product":"falafel"}`,
		"The app refused it, and nothing has changed: ", "Diary of today, Friday, 2026-12-25:", // it saw its own mistake, and the sums
		"The person gets this from the app together with your reply, so do not repeat it: Logged for lunch: Döner",
		"Skyr Natur (Milbona) = skyr, plain yoghurt | have, 500 g | 1 pack 1 kg | 144 kcal 15 P 8 F 2 C",
		"lunch | Alex | Döner | 100% | 700 kcal", "Alex in all: ",
		// It writes the fields in this order, so the ones that others depend on come first.
		`"propertyOrdering":["do","food","part","person1","person2",`, `"propertyOrdering":["do","food","meal","again","person1","person2",`, `"propertyOrdering":["do","what","food","amount",`,
	} {
		if !strings.Contains(seen, strings.TrimSpace(want)) {
			t.Errorf("Gemini did not see %s", want)
		}
	}
}

func TestTheAssistantOpensAPartOfTheApp(t *testing.T) {
	k := atHome(t)
	k.asks(t, [3]string{
		"Call the app Chef", `{"actions":[{"do":"other","area":"settings"}],"reply":""}` + "\n" + plan(t, "", 0, "GET /api/settings") + "\n" + plan(t, "I am Chef now.", 0, `PUT /api/settings {"language":"en","assistant_name":"Chef"}`), "I am Chef now.",
	})
	if got := call[domain.Settings](t, k, http.MethodGet, "/api/settings", nil); got.Assistant != "Chef" {
		t.Errorf("settings = %+v", got)
	}
	seen := k.everything()
	for _, want := range []string{"in the area settings", "PUT /api/settings: ", "PUT /api/household/{person}/name: ", "GET /api/householdnStatus 200: [{"} {
		if !strings.Contains(seen, want) {
			t.Errorf("Gemini did not see %s", want)
		}
	}
	if strings.Contains(seen, "/api/music") {
		t.Error("it got more than it wanted")
	}
}

// The app has its sentences only in English and German.
func TestWhatWasDoneIsSaidInTheLanguageOfTheKitchen(t *testing.T) {
	k := atHome(t)
	k.speak(t, "it")
	k.remote.gemini.when("Translate what a kitchen app says into Italian", `{"text":"Segnato: skyr."}`)
	k.asks(t, [3]string{"100 g of skyr", does(t, "", "", `eat {"food":"skyr","meal":"breakfast","person1":"100 g"}`), "Segnato: skyr."})
}

// Nobody but the person can agree to lose something, whatever the model claims.
func TestTheModelCannotSayYes(t *testing.T) {
	k := atHome(t)
	id := k.known(t, "Marmorkuchen").ID
	forged := fmt.Sprintf(`{"product":"Marmorkuchen","delete":true,"confirmed":"delete product %d"}`, id)
	k.asks(
		t, [3]string{"Forget the marble cake", does(t, "", "", "change_product "+forged), "Everything that the app knows about Marmorkuchen would be gone. Shall I really delete it?"},
		[3]string{"Is there any milk?", plan(t, "", 0, "POST /api/actions/change_product "+forged) + "\n" + plan(t, "No.", 0), "No."},
	)
	k.known(t, "Marmorkuchen")
	if !strings.Contains(k.seen(), "there is no such endpoint") {
		t.Error("an action was called without the check for a yes")
	}
}

// Otherwise people would say all of it again.
func TestWhatIsDoneCountsWhenTheRestFails(t *testing.T) {
	k := atHome(t)
	k.asks(t, [3]string{"100 g of skyr, and how much is that?", does(t, "", "", `eat {"food":"skyr","meal":"breakfast","person1":"100 g"}`, `look_up {"what":"day"}`) + "\nno JSON", "Logged for breakfast: Skyr Natur (Milbona), 100 g for Alex, 144 kcal. Something went wrong with the rest, please say that again."})
}

func TestTheSameMessageTwiceAtOnceIsDoneOnce(t *testing.T) {
	k := atHome(t)
	k.hears("Another 100 g of skyr for Alex", "app", "", 0, 0)
	k.operate(does(t, "", "", `eat {"food":"skyr","meal":"lunch","person1":"100 g","again":true}`), does(t, "", "", `eat {"food":"skyr","meal":"lunch","person1":"100 g","again":true}`))
	k.remote.gemini.gate, k.remote.gemini.gated = make(chan struct{}), operatorQuestion
	open := sync.OnceFunc(func() { close(k.remote.gemini.gate) })
	defer open()
	replies := make(chan string, 2)
	for range 2 {
		go func() { replies <- k.say(t, "Another 100 g of skyr for Alex") }()
	}
	eventually(t, "both sentences", func() bool {
		return strings.Count(k.everything(), "They said: Another") == 2 && k.remote.gemini.waiting.Load() > 0
	})
	time.Sleep(50 * time.Millisecond)
	open()
	for range 2 {
		if got := <-replies; got != "Logged for lunch: Skyr Natur (Milbona), 100 g for Alex, 144 kcal." {
			t.Errorf("reply = %q", got)
		}
	}
	if got := k.diary(t); got != "person1 lunch Skyr Natur (Milbona) 100 g 144" {
		t.Errorf("diary = %s", got)
	}
}

// The model that sorts the sentences knows nothing about the talk before, and once said that it had noted a weight, which nobody had.
func TestTheNextSentenceBelongsToTheMealBefore(t *testing.T) {
	k := atHome(t)
	k.hears("Alex had two falafel for lunch", "app", "", 0, 0)
	k.remote.gemini.when("They said: One weighs", `{"heard":"One weighs 20 grams","kind":"answer","text":"Thanks, I have noted that."}`)
	k.hears("And we had no fries with it", "app", "", 0, 0)
	k.remote.gemini.when("They said: How long do eggs", `{"heard":"How long do eggs take","kind":"answer","text":"Six minutes."}`)
	k.operate(does(t, "", "", `eat {"food":"falafel","meal":"lunch","person1":"2 pcs"}`), does(t, "", "", `eat {"food":"falafel","meal":"lunch","person1":"2 pcs","piece":"20 g"}`), does(t, "They are not in the diary.", ""))
	for _, turn := range [][2]string{
		{"Alex had two falafel for lunch", "How many grams does one piece of Falafel weigh?"},
		{"One weighs 20 grams", "Logged for lunch: Falafel, 2 pcs (40 g) for Alex, 58 kcal."},
		{"And we had no fries with it", "They are not in the diary."},
	} {
		if got := k.say(t, turn[0]); got != turn[1] {
			t.Errorf("%q = %q, want %q", turn[0], got, turn[1])
		}
	}
	k.clock.Advance(4 * time.Minute)
	if got := k.say(t, "How long do eggs take"); got != "Six minutes." {
		t.Errorf("a question later = %q", got)
	}
}
