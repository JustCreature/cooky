package app_test

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// toldBy describes a receipt: "person1 50% 60 | Ketchup -30 g, have, 470 g | missing Burger Buns 1 pcs weight | differs Ketchup 40 g not 30 g | similar 3".
func toldBy(r domain.Receipt) string {
	var entries, fridge, missing, differs, similar []string
	for _, e := range r.Entries {
		entries = append(entries, fmt.Sprintf("%s %s %.0f", e.Person, e.Amount, e.Kcal))
	}
	if r.Removed != nil {
		entries = append(entries, "without "+r.Removed.Person+" "+r.Removed.Name)
	}
	for _, m := range r.Fridge {
		moved := "-" + m.Taken
		if m.Returned != "" {
			moved = "+" + m.Returned
		}
		fridge = append(fridge, m.Name+" "+moved+", "+m.Left)
	}
	for _, m := range r.Missing {
		missing = append(missing, m.Name+" "+m.Amount+" "+m.Reason)
	}
	if r.Dish != nil {
		for _, d := range r.Dish.Differs {
			differs = append(differs, fmt.Sprintf("%s %s not %s", d.Name, d.Dish, d.Recipe))
		}
	}
	for _, e := range r.Similar {
		similar = append(similar, fmt.Sprintf("%d", e.ID))
	}
	text := strings.Join(entries, ", ")
	for _, more := range []struct {
		name string
		all  []string
	}{{"", fridge}, {"missing ", missing}, {"differs ", differs}, {"similar ", similar}} {
		if len(more.all) > 0 {
			text += " | " + more.name + strings.Join(more.all, ", ")
		}
	}
	return text
}

func expectReceipt(t *testing.T, when string, r domain.Receipt, want string) {
	t.Helper()
	if got := toldBy(r); got != want {
		t.Errorf("%s:\n%s\nwant\n%s", when, got, want)
	}
}

// eat logs a part of a recipe for dinner.
func (k kitchen) eat(t *testing.T, recipe domain.Recipe, person string, percent float64) domain.LoggedEntry {
	t.Helper()
	return call[domain.LoggedEntry](t, k, http.MethodPost, "/api/macros/diary",
		map[string]any{"date": today, "person": person, "meal": "dinner", "recipe_id": recipe.ID, "percent": percent})
}

func (k kitchen) change(t *testing.T, method, path string, id int64, body any) domain.Receipt {
	t.Helper()
	return call[domain.Receipt](t, k, method, fmt.Sprintf("/api/macros/%s/%d", path, id), body)
}

func parts(changes ...map[string]any) map[string]any { return map[string]any{"parts": changes} }

// burgers need a bun and a patty of which nobody knows the weight, pickles that are not in the fridge, and two sauces. Every product has 144 kcal per 100 g.
func burgers(t *testing.T) (kitchen, domain.Recipe) {
	t.Helper()
	k := start(t)
	for _, name := range []string{"Burger Buns", "Patties", "Ketchup", "Mayo"} {
		k.addProduct(t, measured(name, "g", 500, 0))
	}
	need := func(name string, amount float64, unit string) map[string]any {
		return map[string]any{"name": name, "amount": amount, "unit": unit, "store_category": "other"}
	}
	return k, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Burger", "servings": 2, "est_total_sec": 600, "steps": ramen["steps"],
		"ingredients": []map[string]any{need("Burger Buns", 1, "pcs"), need("Ketchup", 30, "g"), need("Patties", 1, "pcs"), need("Mayo", 20, "g"), need("Pickles", 2, "pcs"), need("Salt", 0, "g")},
	})
}

const burgerFridge = "Burger Buns have, 500 g; Ketchup have, 500 g; Mayo have, 500 g; Patties have, 500 g"

// The app once refused a burger, because it "did not know the nutrition of any ingredient", and then logged one of nothing but sauce, without a word.
func TestADishSaysWhatIsMissing(t *testing.T) {
	k, burger := burgers(t)
	if got := lacking(burger.Nutrition.Missing); got != "Burger Buns weight, Patties weight, Pickles product" {
		t.Errorf("the recipe lacks %s", got)
	}
	first := k.eat(t, burger, "person1", 50)
	expectReceipt(t, "logged", first.Receipt, "person1 50% 36 | Ketchup -30 g, have, 470 g, Mayo -20 g, have, 480 g | missing Burger Buns 1 pcs weight, Patties 1 pcs weight, Pickles 2 pcs product")
	if why := first.Missing[0].Why; why != "the weight of one piece of Burger Buns is not known" || first.Dish.Parts != 5 || first.Dish.Cooked || len(first.Parts) != 5 || first.Kcal != 36 {
		t.Errorf("logged = %q, %+v", why, first)
	}
	if e := k.entries(t)[0]; e.Parts[2].Name != "Burger Buns" || e.Parts[2].Missing != "weight" || e.Parts[2].Amount != "1 pcs" || e.Parts[2].Kcal != 0 {
		t.Errorf("the diary has %+v", e.Parts)
	}

	// People weigh a bun and say so in the diary.
	dish := *first.DishID
	k.eat(t, burger, "person2", 50)
	bun, pickles := partID(t, first.MacroEntry, "Burger Buns"), partID(t, first.MacroEntry, "Pickles")
	if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", first.ID), parts(map[string]any{"id": bun, "grams": 50})); code != 422 || !strings.Contains(string(answer), "the weight of one piece of Burger Buns is not known") {
		t.Errorf("a part of what nobody knows = %d %s", code, answer)
	}
	expectReceipt(t, "one had it without a bun", k.change(t, http.MethodPatch, "diary", first.ID, parts(map[string]any{"id": bun, "grams": 0})),
		"person1 50% 36 | missing Patties 1 pcs weight, Pickles 2 pcs product")
	expectReceipt(t, "weighed", k.change(t, http.MethodPatch, "dishes", dish, parts(map[string]any{"id": bun, "grams": 100})),
		"person1 50% 36, person2 50% 108 | Burger Buns -100 g, have, 400 g | missing Patties 1 pcs weight, Pickles 2 pcs product")
	expectReceipt(t, "not in the fridge, but weighed", k.change(t, http.MethodPatch, "dishes", dish, parts(map[string]any{"id": pickles, "grams": 30})),
		"person1 50% 36, person2 50% 108 | missing Patties 1 pcs weight, Pickles 2 pcs product")
	jar := k.addProduct(t, measured("Pickled cucumbers", "g", 200, 0))
	expectReceipt(t, "it was this product", k.change(t, http.MethodPatch, "dishes", dish, parts(map[string]any{"id": pickles, "product_id": jar.ID, "grams": 50})),
		"person1 50% 72, person2 50% 144 | Pickled cucumbers -50 g, have, 150 g | missing Patties 1 pcs weight | differs Pickles  not 2 pcs, Pickled cucumbers 2 pcs not ")
	expectReceipt(t, "no patty", k.change(t, http.MethodPatch, "dishes", dish, parts(map[string]any{"product_id": k.known(t, "Patties").ID, "grams": 0})),
		"person1 50% 72, person2 50% 144 | differs Patties  not 1 pcs, Pickles  not 2 pcs, Pickled cucumbers 2 pcs not ")
	if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/dishes/%d", dish), parts(map[string]any{"id": bun, "product_id": jar.ID, "grams": 1})); code != 422 {
		t.Errorf("a bun that is a cucumber = %d %s", code, answer)
	}
}

// Whoever enters the weight of a piece after dinner need not correct the dinner, too.
func TestTheDishOfTodayLearnsWhatWasMissing(t *testing.T) {
	k, burger := burgers(t)
	k.eat(t, burger, "person1", 100)
	learn := func(name string, change map[string]any) {
		t.Helper()
		p := k.known(t, name)
		body := measured(name, "g", *p.Quantity, 0)
		for key, value := range change {
			body[key] = value
		}
		call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", p.ID), body)
	}
	learn("Burger Buns", map[string]any{"grams_per_piece": 100})
	k.expectParts(t, "the weight of a bun", "person1 100% 216: Ketchup 30/30 g, Mayo 20/20 g, Burger Buns 100/100 g, Patties 0/0 g, Pickles 0/0 g")
	learn("Patties", map[string]any{"grams_per_piece": 150, "quantity": 300}) // and there are two left
	k.addProduct(t, measured("Pickles", "g", 200, 0))                         // what is there now was not in the burger
	k.expectParts(t, "nobody knows what a pickle weighs", "person1 100% 432: Ketchup 30/30 g, Mayo 20/20 g, Burger Buns 100/100 g, Patties 150/150 g, Pickles 0/0 g")
	learn("Pickles", map[string]any{"grams_per_piece": 10})
	k.expectParts(t, "all of it", "person1 100% 461: Ketchup 30/30 g, Mayo 20/20 g, Burger Buns 100/100 g, Patties 150/150 g, Pickles 20/20 g")
	k.expectLevels(t, "all of it", "Burger Buns have, 400 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 300 g; Pickles have, 180 g")
	expectReceipt(t, "removed", k.change(t, http.MethodDelete, "diary", k.entries(t)[0].ID, nil),
		"without person1 Burger | Burger Buns +100 g, have, 500 g, Ketchup +30 g, have, 500 g, Mayo +20 g, have, 500 g, Pickles +20 g, have, 200 g")
}

// The dish of today has the name that people used until a moment ago, or the one on the package.
func TestTheDishOfTodayKnowsAProductByItsOtherNames(t *testing.T) {
	const cucumbers = "Gewürzgurken (Edeka)"
	for name, learn := range map[string]func(*testing.T, kitchen, map[string]any){
		"renamed": func(t *testing.T, k kitchen, body map[string]any) { // while nobody knew what one weighs
			p := k.addProduct(t, measured("Pickles", "g", 200, 0))
			call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", p.ID), body)
		},
		"the name on the package": func(t *testing.T, k kitchen, body map[string]any) {
			p := k.addProduct(t, measured(cucumbers, "g", 200, 0))
			body["package_name"], body["scanned"] = "Pickles", true
			call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", p.ID), body)
		},
		"bought again": func(t *testing.T, k kitchen, body map[string]any) {
			delete(body, "grams_per_piece")
			body["barcode"] = misoCode
			k.addProduct(t, body)
			k.runJobs(t)
			k.sees(table{name: "Pickles", size: "200 g (20 x 10 g)", kcal: 144, protein: 10, fat: 8, carbs: 8, photos: "0"})
			k.photograph(t, "/fridge", "", misoCode)
			k.waitForMessage(t, "In the fridge now")
		},
	} {
		t.Run(name, func(t *testing.T) {
			k, burger := burgers(t)
			k.eat(t, burger, "person1", 100)
			body := measured(cucumbers, "g", 200, 0)
			body["grams_per_piece"] = 10
			learn(t, k, body)
			k.expectParts(t, name, "person1 100% 101: Ketchup 30/30 g, Mayo 20/20 g, Burger Buns 0/0 g, Patties 0/0 g, "+cucumbers+" 20/20 g")
		})
	}
}

// A recipe of which nobody knows any calories could be logged, but not after it was cooked in the app.
func TestACookedMealWithUnknownCalories(t *testing.T) {
	k, _ := burgers(t)
	bought := measured("Chips", "g", 100, 0)
	bought["source"], bought["kcal_100g"], bought["protein_100g"], bought["fat_100g"], bought["carbs_100g"] = "shopping", 0, 0, 0, 0
	k.addProduct(t, bought)
	for name, c := range map[string]struct {
		amount     float64
		unit, want string
	}{
		"Burger Buns": {1, "pcs", "person1 50% 0: Burger Buns 0/0 g\nperson2 50% 0: Burger Buns 0/0 g"}, // nobody knows what one weighs
		"Chips":       {40, "g", "person1 50% 0: Chips 20/40 g\nperson2 50% 0: Chips 20/40 g"},          // or what is in them
		"Lettuce":     {1, "pcs", "person1 50% 0: Lettuce 0/0 g\nperson2 50% 0: Lettuce 0/0 g"},         // or whose they are
	} {
		k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", map[string]any{
			"title": "Only " + name, "servings": 2, "est_total_sec": 600, "steps": ramen["steps"],
			"ingredients": []map[string]any{{"name": name, "amount": c.amount, "unit": c.unit, "store_category": "other"}},
		}))
		call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 50}})
		k.expectParts(t, name, c.want)
		for _, e := range k.entries(t) {
			k.change(t, http.MethodDelete, "diary", e.ID, nil)
		}
	}

	id := k.improvise(t, "Salad")
	k.edit(t, id, map[string]any{"ingredients": []map[string]any{{"name": "Lettuce", "amount": 1, "unit": "pcs"}}})
	k.ate(t, id, 100)
	k.expectParts(t, "improvised", "person1 100% 0: Lettuce 0/0 g")
}

func TestADishFromLastWeekStaysAsItWas(t *testing.T) {
	k, burger := burgers(t)
	k.eat(t, burger, "person1", 100)
	k.clock.Advance(7 * 24 * time.Hour)
	bun := measured("Burger Buns", "g", 500, 0)
	bun["grams_per_piece"] = 100
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", k.known(t, "Burger Buns").ID), bun)
	k.expectParts(t, "a week later", "person1 100% 72: Ketchup 30/30 g, Mayo 20/20 g, Burger Buns 0/0 g, Patties 0/0 g, Pickles 0/0 g")
	k.expectLevels(t, "a week later", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g")
}

// People once changed a recipe, deleted what they had logged and logged it again, four times, and always got the first dish.
func TestALoggedDishGoesWithItsLastEntry(t *testing.T) {
	k, burger := burgers(t)
	k.eat(t, burger, "person1", 50)
	second := k.eat(t, burger, "person2", 50)
	expectReceipt(t, "from the same dish", second.Receipt, "person2 50% 36 | missing Burger Buns 1 pcs weight, Patties 1 pcs weight, Pickles 2 pcs product")
	k.expectLevels(t, "once for both", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g")

	both := k.entries(t)
	k.edit(t, burger.ID, map[string]any{"ingredients": []map[string]any{
		{"id": burger.Ingredients[0].ID, "amount": 100, "unit": "g"}, {"id": burger.Ingredients[1].ID, "amount": 40}, {"id": burger.Ingredients[2].ID, "remove": true}, {"id": burger.Ingredients[4].ID, "remove": true},
	}})
	gone := k.change(t, http.MethodDelete, "diary", both[0].ID, nil)
	expectReceipt(t, "one still eats from it", gone, "without person1 Burger | differs Burger Buns 1 pcs not 100 g, Ketchup 30 g not 40 g, Patties 1 pcs not , Pickles 2 pcs not ")
	third := k.eat(t, burger, "person1", 50)
	if *third.DishID != *both[1].DishID {
		t.Error("somebody still eats from the first dish, so it is the same one")
	}
	k.change(t, http.MethodDelete, "diary", third.ID, nil)
	expectReceipt(t, "nobody eats from it", k.change(t, http.MethodDelete, "diary", both[1].ID, nil), "without person2 Burger | Ketchup +30 g, have, 500 g, Mayo +20 g, have, 500 g")
	expectReceipt(t, "as the recipe is now", k.eat(t, burger, "person1", 100).Receipt, "person1 100% 230 | Burger Buns -100 g, have, 400 g, Ketchup -40 g, have, 460 g, Mayo -20 g, have, 480 g")

	// Whoever types other values has still eaten this food.
	only := k.entries(t)[0]
	k.correct(t, only.ID, map[string]any{"macros": map[string]any{"kcal": 700, "protein": 1, "fat": 1, "carbs": 1}})
	k.expectLevels(t, "typed", "Burger Buns have, 400 g; Ketchup have, 460 g; Mayo have, 480 g; Patties have, 500 g")
	k.change(t, http.MethodDelete, "diary", k.eat(t, burger, "person2", 10).ID, nil)
	k.expectLevels(t, "the other one ate nothing", "Burger Buns have, 400 g; Ketchup have, 460 g; Mayo have, 480 g; Patties have, 500 g")
	k.change(t, http.MethodDelete, "diary", only.ID, nil)
	k.expectLevels(t, "nobody ate anything", burgerFridge)
}

func TestWhatWasCookedIsGoneAlsoWithoutADiary(t *testing.T) {
	k, burger := burgers(t)
	k.cook(t, burger)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 100}})
	k.expectParts(t, "cooked", "person1 100% 72: Ketchup 30/30 g, Mayo 20/20 g, Burger Buns 0/0 g, Patties 0/0 g, Pickles 0/0 g")
	const fridge = "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g"
	expectReceipt(t, "nobody ate it", k.change(t, http.MethodDelete, "diary", k.entries(t)[0].ID, nil), "without person1 Burger")
	k.expectLevels(t, "cooked", fridge)
	again := k.eat(t, burger, "person1", 50)
	expectReceipt(t, "logged after all", again.Receipt, "person1 50% 36 | missing Burger Buns 1 pcs weight, Patties 1 pcs weight, Pickles 2 pcs product")
	if k.expectLevels(t, "logged after all", fridge); !again.Dish.Cooked {
		t.Error("it was cooked")
	}

	id := k.improvise(t, "Dip")
	k.edit(t, id, map[string]any{"ingredients": []map[string]any{{"name": "Mayo", "amount": 100, "unit": "g"}, {"name": "Patties", "amount": 2, "unit": "pcs"}, {"name": "Chives", "amount": 1, "unit": "pcs"}}})
	k.ate(t, id, 100)
	dip := k.entries(t)[1]
	if got := toldBy(k.change(t, http.MethodPatch, "diary", dip.ID, map[string]any{"meal": "snack"})); got != "person1 100% 144 | missing Patties 2 pcs weight, Chives 1 pcs product" {
		t.Errorf("improvised = %s", got)
	}
	k.change(t, http.MethodPatch, "dishes", *dip.DishID, parts(map[string]any{"id": partID(t, dip, "Patties"), "grams": 200}, map[string]any{"id": partID(t, dip, "Chives"), "grams": 0}))
	k.expectImprovisations(t, "corrected in the diary", "Dip, paused 0m: Mayo 100 g, Patties 200 g")
	k.change(t, http.MethodDelete, "diary", dip.ID, nil)
	k.expectLevels(t, "improvised", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 380 g; Patties have, 300 g")
	if i := k.improvisation(t, id); len(i.Eaten) != 0 || len(k.ate(t, id, 50).Eaten) != 2 {
		t.Errorf("an improvisation keeps its dish: %+v", i)
	}
	k.expectLevels(t, "eaten again", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 380 g; Patties have, 300 g")
}

// Somebody tells the assistant what they eat, and somebody else taps on "Finish" in the app. That is one dinner.
func TestLoggedAndCookedOnTheSameDayIsOneDish(t *testing.T) {
	const once = "Burger Buns have, 400 g; Ketchup have, 460 g; Mayo have, 480 g; Patties have, 500 g"
	for name, tc := range map[string]struct {
		meal any
		sum  float64
		want []string
	}{
		"only finished": {nil, 161, []string{
			"person1 60% 138: Ketchup 24/40 g, Mayo 12/20 g, Burger Buns 60/100 g", "person1 10% 23: Ketchup 4/40 g, Mayo 2/20 g, Burger Buns 10/100 g",
		}},
		"finished with a meal": {map[string]any{"date": today, "meal": "dinner", "person1_percent": 50}, 253, []string{
			"person1 10% 23: Ketchup 4/40 g, Mayo 2/20 g, Burger Buns 10/100 g",
			"person1 50% 115: Ketchup 20/40 g, Mayo 10/20 g, Burger Buns 50/100 g", "person2 50% 115: Ketchup 20/40 g, Mayo 10/20 g, Burger Buns 50/100 g",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			k, burger := burgers(t)
			k.edit(t, burger.ID, map[string]any{"ingredients": []map[string]any{{"id": burger.Ingredients[2].ID, "remove": true}, {"id": burger.Ingredients[4].ID, "remove": true}}})
			first := k.eat(t, burger, "person1", 60)
			k.log(t, map[string]any{"recipe_id": burger.ID, "percent": 10}) // before that, at lunch
			k.change(t, http.MethodPatch, "dishes", *first.DishID, parts(map[string]any{"product_id": k.known(t, "Burger Buns").ID, "grams": 100}))
			k.cook(t, burger)
			ketchup := k.active(t).Session.Used[0]
			call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/cooking/used/%d", ketchup.ID), map[string]any{"grams": 40, "only_this_time": true})
			body := map[string]any{"outcome": "completed"}
			if tc.meal != nil {
				body["meal"] = tc.meal
			}
			call[any](t, k, http.MethodPost, "/api/cooking/finish", body)
			k.expectParts(t, "as it was cooked", tc.want...)
			var sum float64
			for _, day := range call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from="+today+"&to="+today, nil) {
				sum += day.Kcal
			}
			if math.Round(sum) != tc.sum {
				t.Errorf("the day has %.0f kcal, want %.0f", sum, tc.sum)
			}
			k.expectLevels(t, "taken once", once)
			for _, e := range k.entries(t) {
				k.change(t, http.MethodDelete, "diary", e.ID, nil)
			}
			k.expectLevels(t, "cooked, so it is gone", once)
		})
	}

	k, burger := burgers(t)
	k.cook(t, burger)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	k.expectLevels(t, "cooked first", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g")
	k.eat(t, burger, "person1", 50)
	k.expectLevels(t, "logged later", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g")
}

func TestWhatWasEatenIsNoLongerPlanned(t *testing.T) {
	k, burger := burgers(t)
	k.plan(t, burger, true)
	if k.needs(t) == "" {
		t.Fatal("nothing to buy")
	}
	first := k.eat(t, burger, "person1", 50)
	if !first.Dish.Unplanned || k.saved(t, burger.ID).IsPlanned || k.needs(t) != "" {
		t.Errorf("still planned: %+v, to buy: %s", first.Dish, k.needs(t))
	}
	k.plan(t, burger, true) // for tomorrow
	if second := k.eat(t, burger, "person2", 50); second.Dish.Unplanned || !k.saved(t, burger.ID).IsPlanned {
		t.Error("the other one ate the same burger, and not the one of tomorrow")
	}
}

func TestReceiptsOfFoodThatIsNoDish(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 500, 400))
	eat := func(more map[string]any) domain.LoggedEntry {
		t.Helper()
		body := map[string]any{"date": today, "person": "person1", "meal": "lunch", "product_id": cheese.ID, "amount": 100}
		for key, value := range more {
			body[key] = value
		}
		return call[domain.LoggedEntry](t, k, http.MethodPost, "/api/macros/diary", body)
	}
	first := eat(nil)
	expectReceipt(t, "eaten", first.Receipt, "person1 100 g 144 | Cheese -100 g, have, 400 g")
	if first.Left != "have, 400 g" || first.Dish != nil || first.Name != "Cheese" {
		t.Errorf("first = %+v", first)
	}
	eat(map[string]any{"person": "person2"})
	eat(map[string]any{"meal": "dinner"})
	expectReceipt(t, "logged twice", eat(nil).Receipt, fmt.Sprintf("person1 100 g 144 | Cheese -100 g, low, 100 g | similar %d", first.ID))
	expectReceipt(t, "more of it", k.change(t, http.MethodPatch, "diary", first.ID, map[string]any{"times": 1.5}), "person1 150 g 216 | Cheese -50 g, low, 50 g | similar 4")
	expectReceipt(t, "another day", k.change(t, http.MethodPatch, "diary", first.ID, map[string]any{"date": "2026-12-24"}), "person1 150 g 216")
	expectReceipt(t, "removed", k.change(t, http.MethodDelete, "diary", 4, nil), "without person1 Cheese | Cheese +100 g, have, 150 g")
}

// An improvisation follows what people say about its dish in the diary, also about what nobody can weigh.
func TestMissingPartsOfAnImprovisation(t *testing.T) {
	k, _ := burgers(t)
	cook := func(title string, needs ...map[string]any) int64 {
		t.Helper()
		id := k.improvise(t, title)
		k.edit(t, id, map[string]any{"ingredients": needs})
		k.ate(t, id, 100)
		return id
	}
	id := cook("Toast", map[string]any{"name": "Mayo", "amount": 100, "unit": "g"}, map[string]any{"name": "Burger Buns", "amount": 1, "unit": "pcs"}, map[string]any{"name": "Chives", "amount": 1, "unit": "pcs"})
	toast := k.entries(t)[0]
	expectReceipt(t, "chives are in no fridge", k.change(t, http.MethodPatch, "dishes", *toast.DishID, parts(map[string]any{"id": partID(t, toast, "Chives"), "grams": 5})),
		"person1 100% 144 | missing Burger Buns 1 pcs weight, Chives 5 g product")
	k.expectImprovisations(t, "chives are in no fridge", "Toast, paused 0m: Mayo 100 g, Burger Buns 1 pcs, Chives 5 g")
	expectReceipt(t, "it was ketchup", k.change(t, http.MethodPatch, "dishes", *toast.DishID, parts(map[string]any{"id": partID(t, k.entries(t)[0], "Chives"), "product_id": k.known(t, "Ketchup").ID, "grams": 100})),
		"person1 100% 288 | Ketchup -100 g, have, 400 g | missing Burger Buns 1 pcs weight")

	side := cook("Bread", map[string]any{"name": "Burger Buns", "amount": 50, "unit": "g"})
	call[any](t, k, http.MethodPost, improvised(id, "merge"), map[string]any{"other_id": side})
	k.expectImprovisations(t, "merged", "Toast, paused 0m: Mayo 100 g, Burger Buns 1 pcs, Ketchup 100 g, Burger Buns 50 g")
	merged := k.entries(t)[0]
	expectReceipt(t, "one of the buns is still unknown", k.change(t, http.MethodPatch, "diary", merged.ID, map[string]any{"meal": "snack"}), "person1 100% 360 | missing Burger Buns 1 pcs weight")
	k.expectLevels(t, "merged", "Burger Buns have, 450 g; Ketchup have, 400 g; Mayo have, 400 g; Patties have, 500 g")
}

// They tell the assistant what they eat, and finish cooking in the app after midnight.
func TestFinishedAfterMidnightIsStillTheSameDish(t *testing.T) {
	k, burger := burgers(t)
	k.cook(t, burger)
	k.eat(t, burger, "person1", 50)
	k.clock.Advance(12 * time.Hour)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	k.expectLevels(t, "taken once", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g")
	if second := k.eat(t, burger, "person2", 50); !second.Dish.Cooked || second.Dish.ID != *k.entries(t)[0].DishID {
		t.Errorf("another dish: %+v", second.Dish)
	}
	k.expectLevels(t, "the other one ate, too", "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g")
}

// Leftovers have left the fridge when somebody cooked them.
func TestLeftoversLeaveTheFridgeOnce(t *testing.T) {
	const cooked = "Burger Buns have, 500 g; Ketchup have, 470 g; Mayo have, 480 g; Patties have, 500 g"
	const twice = "Burger Buns have, 500 g; Ketchup have, 440 g; Mayo have, 460 g; Patties have, 500 g"
	type portion struct {
		person, meal string
		percent      float64
		want         string // "same 0" is the cooked dish with nothing left, and "new" another one
	}
	for name, tc := range map[string]struct {
		day     string  // when it was cooked
		eaten   float64 // of it, on that day. Nobody has logged it when that is 0
		portion []portion
		fridge  string
	}{
		"all that was left":             {"2026-12-24", 60, []portion{{"person1", "lunch", 40, "same 0"}}, cooked},
		"nothing was left":              {"2026-12-24", 100, []portion{{"person1", "lunch", 40, "new"}}, twice},
		"less than that was left":       {"2026-12-24", 70, []portion{{"person1", "lunch", 40, "new"}}, twice},
		"three days ago":                {"2026-12-22", 60, []portion{{"person1", "lunch", 30, "same 10"}}, cooked},
		"four days ago":                 {"2026-12-21", 60, []portion{{"person1", "lunch", 40, "new"}}, twice},
		"nobody has logged it":          {"2026-12-24", 0, []portion{{"person1", "lunch", 33.4, "same 66.6"}, {"person2", "lunch", 33.4, "same 33.2"}, {"person1", "dinner", 33.4, "same 0"}}, cooked},
		"two people at one table":       {"2026-12-24", 40, []portion{{"person1", "lunch", 50, "same 10"}, {"person2", "lunch", 50, "same -40"}}, cooked},
		"more at another meal":          {"2026-12-24", 40, []portion{{"person1", "lunch", 60, "same 0"}, {"person1", "dinner", 50, "new"}, {"person2", "dinner", 50, "new"}}, twice},
		"a small and then a large part": {"2026-12-24", 60, []portion{{"person1", "lunch", 10, "same 30"}, {"person2", "dinner", 50, "new"}}, twice},
	} {
		t.Run(name, func(t *testing.T) {
			k, burger := burgers(t)
			k.cook(t, burger)
			call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "meal": map[string]any{"date": tc.day, "meal": "dinner", "person1_percent": 100}})
			first := call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+tc.day, nil)[0]
			if tc.eaten > 0 {
				k.correct(t, first.ID, map[string]any{"percent": tc.eaten})
			} else {
				k.change(t, http.MethodDelete, "diary", first.ID, nil)
			}
			k.edit(t, burger.ID, map[string]any{"title": "Our burger"})
			for _, p := range tc.portion {
				got := call[domain.LoggedEntry](t, k, http.MethodPost, "/api/macros/diary", map[string]any{"date": today, "person": p.person, "meal": p.meal, "recipe_id": burger.ID, "percent": p.percent})
				state := "new"
				if got.Dish.Left != nil {
					state = fmt.Sprintf("same %g", *got.Dish.Left)
				}
				if same := *got.DishID == *first.DishID; state != p.want || same != got.Dish.Cooked || same != (got.Dish.CookedOn == tc.day) || got.Date != today {
					t.Errorf("%s at %s = %s of %+v, want %s", p.person, p.meal, state, got.Dish, p.want)
				}
			}
			k.expectLevels(t, "logged", tc.fridge)
			for _, e := range k.entries(t) {
				k.change(t, http.MethodDelete, "diary", e.ID, nil)
			}
			k.expectLevels(t, "deleted", cooked)
		})
	}
}

func TestLeftoversAreWhatWasCooked(t *testing.T) {
	k, burger := burgers(t)
	k.plan(t, burger, true)
	k.cook(t, burger)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed", "meal": map[string]any{"date": "2026-12-24", "meal": "dinner", "person1_percent": 50}})
	yesterday := call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date=2026-12-24", nil)
	k.change(t, http.MethodDelete, "diary", yesterday[1].ID, nil)
	k.correct(t, yesterday[0].ID, map[string]any{"macros": map[string]any{"kcal": 700, "protein": 1, "fat": 1, "carbs": 1}}) // still a half of it
	k.correct(t, yesterday[0].ID, map[string]any{"times": 1.4})
	k.edit(t, burger.ID, map[string]any{"ingredients": []map[string]any{{"id": burger.Ingredients[1].ID, "amount": 100}}})
	k.plan(t, burger, true) // for the weekend

	rest := k.eat(t, burger, "person1", 30)
	expectReceipt(t, "the rest", rest.Receipt, "person1 30% 22 | missing Burger Buns 1 pcs weight, Patties 1 pcs weight, Pickles 2 pcs product | differs Ketchup 30 g not 100 g")
	if *rest.Dish.Left != 0 || rest.Dish.CookedOn != "2026-12-24" || rest.Dish.Unplanned || !k.saved(t, burger.ID).IsPlanned {
		t.Errorf("the rest of yesterday = %+v", rest.Dish)
	}
	if more := k.change(t, http.MethodPatch, "diary", rest.ID, map[string]any{"percent": 10}); *more.Dish.Left != 20 {
		t.Errorf("a smaller portion leaves %+v", more.Dish)
	}
	if gone := k.change(t, http.MethodDelete, "diary", rest.ID, nil); *gone.Dish.Left != 30 || len(gone.Fridge) != 0 {
		t.Errorf("removed = %+v", gone)
	}

	// On the stove is a fresh one, and nobody means the old one.
	k.cook(t, burger)
	fresh := k.eat(t, burger, "person2", 30)
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	if *fresh.DishID == *yesterday[0].DishID {
		t.Error("the fresh burger is the one from yesterday")
	}
	k.expectLevels(t, "cooked twice", "Burger Buns have, 500 g; Ketchup have, 370 g; Mayo have, 460 g; Patties have, 500 g")
}

func TestLeftoversOfAnImprovisation(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.addProduct(t, measured("Tofu", "g", 400, 0))
	id := k.improvise(t, "Tofu")
	k.edit(t, id, map[string]any{"ingredients": []map[string]any{{"name": "Tofu", "amount": 100, "unit": "g"}}})
	k.notes(t, id, "I fry it", "", "")
	k.ate(t, id, 60)
	k.change(t, http.MethodDelete, "diary", k.entries(t)[1].ID, nil)
	k.remote.gemini.when("What they said and did", writtenDish)
	call[any](t, k, http.MethodPost, improvised(id, "write"), map[string]any{})
	k.settled(t, id)
	rest := call[domain.LoggedEntry](t, k, http.MethodPost, "/api/macros/diary", map[string]any{"date": "2026-12-26", "person": "person2", "meal": "lunch", "recipe_id": *k.improvisation(t, id).RecipeID, "percent": 40})
	if !rest.Dish.Cooked || *rest.Dish.Left != 0 || rest.Dish.CookedOn != today || *rest.DishID != *k.entries(t)[0].DishID {
		t.Errorf("the rest = %+v", rest.Dish)
	}
	k.expectLevels(t, "the next day", "Tofu have, 300 g")
}
