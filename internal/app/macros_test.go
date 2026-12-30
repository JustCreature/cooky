package app_test

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

const today = "2026-12-25"

func (k kitchen) log(t *testing.T, entry map[string]any) {
	t.Helper()
	body := map[string]any{"date": today, "person": "person1", "meal": "lunch"}
	for key, value := range entry {
		body[key] = value
	}
	call[any](t, k, http.MethodPost, "/api/macros/diary", body)
}

// diary lists today as "person meal name amount kcal", with one line per entry.
func (k kitchen) diary(t *testing.T) string {
	t.Helper()
	var out []string
	for _, e := range call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil) {
		out = append(out, fmt.Sprintf("%s %s %s %s %.0f", e.Person, e.Meal, e.Name, e.Amount, e.Kcal))
	}
	return strings.Join(out, "\n")
}

func TestFoodDiary(t *testing.T) {
	k := start(t)
	tofu := k.addProduct(t, product("Tofu", "have")) // 144 kcal, P 15
	egg := product("Eggs", "have")
	egg["default_unit"], egg["grams_per_piece"], egg["kcal_100g"] = "pcs", 60, 150
	eggs := k.addProduct(t, egg)
	noodles := product("Ramen noodles", "have")
	noodles["kcal_100g"] = 350
	k.addProduct(t, noodles)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen) // 200 g noodles, 2 eggs

	k.log(t, map[string]any{"product_id": tofu.ID, "amount": 150})
	k.log(t, map[string]any{"product_id": eggs.ID, "amount": 2, "unit": "pcs", "meal": "breakfast"})
	k.log(t, map[string]any{"recipe_id": recipe.ID, "percent": 55, "meal": "dinner"})
	k.log(t, map[string]any{"name": "Croissant", "macros": map[string]any{"kcal": 230, "protein": 5, "fat": 12, "carbs": 26}, "person": "person2"})
	k.log(t, map[string]any{"name": "Apple", "macros": map[string]any{"kcal": 80, "protein": 0, "fat": 0, "carbs": 20}, "date": "2026-12-24"})

	want := "person1 lunch Tofu 150 g 216\nperson1 breakfast Eggs 2 pcs (120 g) 180\nperson1 dinner Spicy Miso Ramen 55% 484\nperson2 lunch Croissant  230"
	if got := k.diary(t); got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	totals := call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from=2026-12-01&to=2026-12-31", nil)
	if len(totals) != 3 || totals[0].Date != "2026-12-24" || math.Round(totals[1].Kcal) != 880 || totals[2].Person != "person2" {
		t.Errorf("totals = %+v", totals)
	}

	entry := call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil)[0]
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/macros/diary/%d", entry.ID), nil)
	if got := k.diary(t); strings.Contains(got, "Tofu") {
		t.Errorf("after removing tofu: %s", got)
	}
}

// lacking describes what nobody knows: "Eggs weight, Noodles product".
func lacking(all []domain.Missing) string {
	var names []string
	for _, m := range all {
		names = append(names, m.Name+" "+m.Reason)
	}
	return strings.Join(names, ", ")
}

func TestRecipeNutritionNamesWhatIsMissing(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Eggs", "have")) // the weight of one egg is unknown
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	if got := recipe.Nutrition; got.Kcal != 0 || lacking(got.Missing) != "Ramen noodles product, Eggs weight" || got.Missing[1].Why != "the weight of one piece of Eggs is not known" {
		t.Errorf("nutrition = %+v", got)
	}
	hasNutrition := func() bool {
		return call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)[0].HasNutrition
	}
	if hasNutrition() {
		t.Error("the list says that this recipe can be logged")
	}
	noodles := product("Ramen Noodles", "have")
	noodles["source"] = "shopping" // just bought, nobody has entered its nutrition
	noodles["kcal_100g"], noodles["protein_100g"], noodles["fat_100g"], noodles["carbs_100g"] = 0, 0, 0, 0
	bought := k.addProduct(t, noodles)
	if hasNutrition() {
		t.Error("the list says that this recipe can be logged, but nothing is known about the noodles")
	}
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", bought.ID), product("Ramen Noodles", "have"))
	if !hasNutrition() {
		t.Error("the list does not know that this recipe can be logged now")
	}
	recipe = call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	if got := recipe.Nutrition; got.Kcal != 288 || got.Protein != 30 || lacking(got.Missing) != "Eggs weight" {
		t.Errorf("nutrition = %+v", got)
	}
}

func TestDiaryRefusesEntriesWithoutNumbers(t *testing.T) {
	k := start(t)
	empty := product("Salt", "have")
	empty["kcal_100g"], empty["protein_100g"], empty["fat_100g"], empty["carbs_100g"] = 0, 0, 0, 0
	empty["source"] = "shopping" // nobody has entered its nutrition yet
	salt := k.addProduct(t, empty)
	tofu := k.addProduct(t, product("Tofu", "have"))
	kcal := map[string]any{"kcal": 800, "protein": 9, "fat": 9, "carbs": 9}
	tea := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Tea", "servings": 1, "est_total_sec": 0, "steps": ramen["steps"], "ingredients": []map[string]any{{"name": "Mint", "amount": 0, "unit": "g", "store_category": "produce"}},
	})
	for name, tc := range map[string]struct {
		body map[string]any
		code int
	}{
		"nothing chosen":           {map[string]any{}, 422},
		"no calories":              {map[string]any{"name": "Cake"}, 422},
		"no amount":                {map[string]any{"product_id": tofu.ID}, 422},
		"piece without weight":     {map[string]any{"product_id": tofu.ID, "amount": 1, "unit": "pcs"}, 422},
		"unknown nutrition":        {map[string]any{"product_id": salt.ID, "amount": 5}, 422},
		"a recipe without amounts": {map[string]any{"recipe_id": tea.ID, "percent": 50}, 422},
		"no part of a dish":        {map[string]any{"name": "Cake", "macros": kcal, "percent": 0}, 422},
		"two kinds of values":      {map[string]any{"name": "Cake", "amount": 50, "macros": kcal, "per_100g": kcal}, 422},
		"per 100 g, but no amount": {map[string]any{"name": "Cake", "per_100g": kcal}, 422},
		"pieces per 100 g":         {map[string]any{"name": "Cake", "per_100g": kcal, "amount": 2, "unit": "pcs"}, 422},
		"nobody is sure":           {map[string]any{"name": "Cake", "macros": kcal, "source": "label"}, 422},
		"no part of a product":     {map[string]any{"product_id": tofu.ID, "amount": 5, "percent": 0}, 422},
		"unknown product":          {map[string]any{"product_id": 99, "amount": 5}, 404},
		"not a date":               {map[string]any{"name": "Cake", "date": "25.12."}, 422},
	} {
		body := map[string]any{"date": today, "person": "person1", "meal": "lunch"}
		for key, value := range tc.body {
			body[key] = value
		}
		if code, answer := k.send(t, http.MethodPost, "/api/macros/diary", body); code != tc.code {
			t.Errorf("%s = %d %s", name, code, answer)
		}
	}
	if code, _ := k.send(t, http.MethodGet, "/api/macros/totals?from=2026-01-01&to=2036-01-01", nil); code != 422 {
		t.Errorf("ten years = %d, want 422", code)
	}
}

func TestGoals(t *testing.T) {
	k := start(t)
	people := func() []domain.Profile {
		t.Helper()
		return call[[]domain.Profile](t, k, http.MethodGet, "/api/household", nil)
	}
	set := func(person string, goals map[string]any) int {
		t.Helper()
		code, _ := k.send(t, http.MethodPut, "/api/household/"+person+"/goals", goals)
		return code
	}
	both := map[string]any{"by": "calories", "kcal": 1500, "protein": 120, "fat": 65, "carbs": 220} // these grams have 1945 kcal
	if code := set("person1", both); code != 204 {
		t.Fatalf("calories = %d", code)
	}
	if got := people(); got[0].Goals != (domain.Goals{By: "calories", Kcal: 1500}) || got[1].Goals != (domain.Goals{By: "calories", Kcal: 2000}) {
		t.Errorf("people = %+v, want only calories", got)
	}
	both["by"] = "macros"
	if code := set("person2", both); code != 204 {
		t.Fatalf("macros = %d", code)
	}
	if got := people(); got[0].Goals.Kcal != 1500 || got[1].Goals != (domain.Goals{By: "macros", Kcal: 1945, Protein: 120, Fat: 65, Carbs: 220}) {
		t.Errorf("people = %+v, want the calories of the grams", got)
	}
	for _, by := range []string{"calories", "macros", "steps"} {
		if code := set("person1", map[string]any{"by": by, "kcal": 0}); code != 422 {
			t.Errorf("no goal by %s = %d, want 422", by, code)
		}
	}
}

func TestNames(t *testing.T) {
	k := start(t)
	names := func() string {
		t.Helper()
		var out []string
		for _, p := range call[[]domain.Profile](t, k, http.MethodGet, "/api/household", nil) {
			out = append(out, fmt.Sprint(p.DisplayName, " ", p.HasName))
		}
		return strings.Join(out, ", ")
	}
	if got := names(); got != "Person 1 false, Person 2 false" {
		t.Errorf("before = %s", got)
	}
	call[any](t, k, http.MethodPut, "/api/household/person1/name", map[string]any{"name": " Mary  Ann "})
	if code, answer := k.send(t, http.MethodPut, "/api/household/person2/name", map[string]any{"name": "mary ann"}); code != 422 || !strings.Contains(string(answer), "already called Mary Ann") {
		t.Errorf("the same name = %d %s", code, answer)
	}
	if got := names(); got != "Mary Ann true, Person 2 false" {
		t.Errorf("after = %s", got)
	}
	call[any](t, k, http.MethodPut, "/api/household/person1/name", map[string]any{"name": ""})
	if got := names(); got != "Person 1 false, Person 2 false" {
		t.Errorf("forgotten = %s", got)
	}
}

func TestTheBotAsksForNamesOnce(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	const question = "should the app call you “Alex”, as in Telegram?"
	asked := func(want int, when string) {
		t.Helper()
		if n := strings.Count(k.remote.telegram.messages(), question); n != want {
			t.Errorf("asked %d times %s, want %d", n, when, want)
		}
	}
	k.operate(plan(t, "Really delete the tofu?", 0), plan(t, "Done.", 0), plan(t, "Hello!", 0), plan(t, "What do you mean?", 0), plan(t, "Hi there!", 0))
	k.remote.telegram.receive(partnerA, "/task Soak beans")
	k.waitForMessage(t, "Added to the kitchen tasks: Soak beans")
	k.remote.telegram.receive(partnerA, "delete the tofu")
	k.waitForMessage(t, "to 101: Really delete the tofu?")
	asked(0, "between a question and its answer")
	k.remote.telegram.receive(partnerA, "yes")
	k.waitForMessage(t, "to 101: Done.\n\nBy the way, "+question)
	k.remote.telegram.receive(partnerA, "Yes!")
	k.waitForMessage(t, "to 101: Nice to meet you, Alex.")
	k.remote.telegram.receive(partnerA, "hi")
	k.waitForMessage(t, "to 101: Hello!")
	k.remote.telegram.receive(partnerA, "yes") // to what?
	k.waitForMessage(t, "to 101: What do you mean?")
	asked(1, "for one person")

	k.remote.telegram.receive(partnerB, "/start")
	k.waitForMessage(t, "By the way, what should the app call you?") // Alex is taken
	k.remote.telegram.receive(partnerB, "/name")
	k.waitForMessage(t, "to 102: Sorry, that did not work: invalid: the other person is already called Alex")
	k.remote.telegram.receive(partnerA, "/name Sam")
	k.waitForMessage(t, "to 101: Nice to meet you, Sam.")
	k.remote.telegram.receive(partnerB, "hi")
	k.waitForMessage(t, "to 102: Hi there!")
	asked(1, "for two people")
	if got := k.seen(); !strings.Contains(got, `The people are "person1" (called Sam) "person2" (name not known). You talk with "person2", whose first name is Alex.`) {
		t.Error("the assistant does not know the names")
	}
}

func TestANameFromTelegramCanBeMissing(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	send := func(text string) {
		k.remote.telegram.send(partnerA, map[string]any{"text": text, "from": map[string]any{"id": partnerA, "first_name": " "}})
	}
	send("/start")
	k.waitForMessage(t, "By the way, what should the app call you?")
	send("/name  Mary   Ann ")
	k.waitForMessage(t, "to 101: Nice to meet you, Mary Ann.")
	send("/name")
	k.waitForMessage(t, "to 101: Sorry, that did not work: invalid: send your name with it, for example /name Sam")
	if name := call[[]domain.Profile](t, k, http.MethodGet, "/api/household", nil)[0].DisplayName; name != "Mary Ann" {
		t.Errorf("name = %q, want the one from before", name)
	}
}

// sure is the confidence in percent, or -1 when it is not known.
func sure(o domain.Origin) int {
	if o.Confidence == nil {
		return -1
	}
	return *o.Confidence
}

func TestEveryCalorieHasASourceAndAConfidence(t *testing.T) {
	k := start(t)
	noodles := product("Ramen noodles", "have") // 144 kcal per 100 g, 200 g in the recipe
	noodles["source"], noodles["confidence"] = "estimate", 70
	k.addProduct(t, noodles)
	egg := product("Eggs", "have") // 2 pieces of 50 g in the recipe
	egg["default_unit"], egg["grams_per_piece"], egg["confidence"] = "pcs", 50, 20
	if eggs := k.addProduct(t, egg); eggs.Source != "manual" || sure(eggs.Origin) != 100 { // what people type is not a guess
		t.Errorf("typed product = %+v", eggs.Origin)
	}
	bought := product("Foil", "have")
	bought["source"], bought["confidence"] = "shopping", 50
	if foil := k.addProduct(t, bought); sure(foil.Origin) != -1 {
		t.Errorf("a product without nutrition has the confidence %d", sure(foil.Origin))
	}

	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	if o := recipe.Nutrition.Origin; o.Source != "mixed" || sure(o) != 80 { // two thirds of the calories at 70 %, one third at 100 %
		t.Errorf("recipe = %s %d%%, want mixed 80%%", o.Source, sure(o))
	}

	call[any](t, k, http.MethodPost, "/api/cooking/start", map[string]any{"recipe_id": recipe.ID})
	session := k.active(t).Session
	if len(session.Used) != 2 || session.Used[0].Source != "estimate" || sure(session.Used[0].Origin) != 70 {
		t.Fatalf("used = %+v", session.Used)
	}
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{
		"outcome": "completed", "meal": map[string]any{"date": today, "meal": "dinner", "person1_percent": 100},
	})
	k.log(t, map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 432, "protein": 0, "fat": 0, "carbs": 0}, "source": "estimate", "confidence": 50})
	k.log(t, map[string]any{"name": "Croissant", "macros": map[string]any{"kcal": 230, "protein": 5, "fat": 12, "carbs": 26}, "person": "person2"})

	var got []string
	for _, e := range call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil) {
		got = append(got, fmt.Sprintf("%s %s %d", e.Name, e.Source, sure(e.Origin)))
	}
	for _, d := range call[[]domain.DayTotal](t, k, http.MethodGet, "/api/macros/totals?from="+today+"&to="+today, nil) {
		got = append(got, fmt.Sprintf("%s %s %d", d.Person, d.Source, sure(d.Origin)))
	}
	want := "Spicy Miso Ramen mixed 80, Döner estimate 50, Croissant manual 100, person1 mixed 65, person2 manual 100"
	if strings.Join(got, ", ") != want {
		t.Errorf("origins =\n%s\nwant\n%s", strings.Join(got, ", "), want)
	}
}

func TestCorrectingADiaryEntry(t *testing.T) {
	k := start(t)
	k.log(t, map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 650, "protein": 35, "fat": 28, "carbs": 60}, "source": "estimate", "confidence": 55})
	entry := func() domain.MacroEntry {
		return call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil)[0]
	}
	path := fmt.Sprintf("/api/macros/diary/%d", entry().ID)
	call[any](t, k, http.MethodPatch, path, map[string]any{"meal": "dinner", "name": " Dürüm "})
	if e := entry(); e.Name != "Dürüm" || e.Meal != "dinner" || e.Person != "person1" || e.Kcal != 650 || sure(e.Origin) != 55 {
		t.Errorf("another name and meal changed the calories: %+v", e)
	}
	call[any](t, k, http.MethodPatch, path, map[string]any{"macros": map[string]any{"kcal": 800, "protein": 40, "fat": 35, "carbs": 70}})
	if e := entry(); e.Kcal != 800 || e.Protein != 40 || e.Source != "manual" || sure(e.Origin) != 100 {
		t.Errorf("corrected = %+v", e)
	}
	call[any](t, k, http.MethodPatch, path, map[string]any{"amount": " 1 piece "})
	call[any](t, k, http.MethodPatch, path, map[string]any{"name": "Dürüm"})
	if e := entry(); e.Amount != "1 piece" || e.Kcal != 800 {
		t.Errorf("with a portion = %+v", e)
	}
	call[any](t, k, http.MethodPatch, path, map[string]any{"amount": ""})
	if e := entry(); e.Amount != "" {
		t.Errorf("portion = %q, want none", e.Amount)
	}
	if code, _ := k.send(t, http.MethodPatch, "/api/macros/diary/99", map[string]any{"name": "Nothing"}); code != 404 {
		t.Errorf("an entry that does not exist = %d, want 404", code)
	}
}
