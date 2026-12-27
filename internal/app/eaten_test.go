package app_test

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// entries returns today's diary.
func (k kitchen) entries(t *testing.T) []domain.MacroEntry {
	t.Helper()
	return call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date="+today, nil)
}

func (k kitchen) correct(t *testing.T, id int64, change map[string]any) {
	t.Helper()
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", id), change)
}

func TestWhatSomebodyEatsLeavesTheFridge(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 500, 400))
	eggs := k.addProduct(t, measured("Eggs", "pcs", 6, 10))
	bread := k.addProduct(t, product("Bread", "have")) // nobody knows how much
	eat := func(product domain.Product, amount float64, unit string) int64 {
		t.Helper()
		k.log(t, map[string]any{"product_id": product.ID, "amount": amount, "unit": unit})
		list := k.entries(t)
		return list[len(list)-1].ID
	}
	remove := func(id int64) {
		t.Helper()
		call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/macros/diary/%d", id), nil)
	}

	eat(cheese, 100, "g")
	slice := eat(bread, 50, "g")
	eat(eggs, 120, "g")                                                                                                     // two of them
	k.log(t, map[string]any{"name": "Cheese", "macros": map[string]any{"kcal": 300, "protein": 20, "fat": 25, "carbs": 0}}) // in a restaurant
	k.expectLevels(t, "eaten", "Bread have; Cheese have, 400 g; Eggs have, 4 pcs")

	more := eat(cheese, 320, "g")
	k.expectLevels(t, "not much is left", "Bread have; Cheese low, 80 g; Eggs have, 4 pcs")
	last := eat(cheese, 200, "g") // more than the fridge knew about
	k.expectLevels(t, "nothing is left", "Bread have; Cheese out; Eggs have, 4 pcs")

	remove(last)
	k.expectLevels(t, "only what was there comes back", "Bread have; Cheese low, 80 g; Eggs have, 4 pcs")
	remove(more)
	remove(slice)
	k.expectLevels(t, "none of it was eaten", "Bread have; Cheese have, 400 g; Eggs have, 4 pcs")

	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", eggs.ID), nil)
	for _, e := range k.entries(t) {
		remove(e.ID) // also what is no longer in the fridge
	}
	k.expectLevels(t, "an empty diary", "Bread have; Cheese have, 500 g")
}

func TestAnotherPortionOfWhatTheFridgeDidNotHave(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 80, 400))
	ham := k.addProduct(t, measured("Ham", "g", 100, 400))
	bread := k.addProduct(t, product("Bread", "have")) // nobody knows how much
	eat := func(product domain.Product, grams float64) int64 {
		t.Helper()
		k.log(t, map[string]any{"product_id": product.ID, "amount": grams})
		list := k.entries(t)
		return list[len(list)-1].ID
	}

	much := eat(cheese, 200) // 80 of them were there
	k.correct(t, much, map[string]any{"times": 0.5})
	k.expectLevels(t, "100 g are still more than there was", "Bread have; Cheese out; Ham have, 100 g")
	k.correct(t, much, map[string]any{"times": 0.5})
	k.expectLevels(t, "50 of the 80 g", "Bread have; Cheese low, 30 g; Ham have, 100 g")

	slices := eat(ham, 80)
	k.correct(t, slices, map[string]any{"times": 2})
	k.expectLevels(t, "more than there was", "Bread have; Cheese low, 30 g; Ham out")
	k.correct(t, slices, map[string]any{"times": 0.5})
	k.expectLevels(t, "the first portion again", "Bread have; Cheese low, 30 g; Ham low, 20 g")

	// "I ate 50 g of the bread, 300 g are left. No, it was 75 g." Then 300 g are still left.
	slice := eat(bread, 50)
	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", bread.ID), map[string]any{"quantity": 300})
	k.correct(t, slice, map[string]any{"times": 1.5})
	k.expectLevels(t, "counted after the meal", "Bread have, 300 g; Cheese low, 30 g; Ham low, 20 g")
	k.correct(t, slice, map[string]any{"times": 0.5})
	k.expectLevels(t, "none of it came from what was counted", "Bread have, 300 g; Cheese low, 30 g; Ham low, 20 g")
}

func TestTwoPeopleShareSomethingFromTheFridge(t *testing.T) {
	k := start(t)
	pizza := k.addProduct(t, measured("Pizza", "g", 400, 400))
	for person, percent := range map[string]float64{"person1": 62.5, "person2": 37.5} {
		k.log(t, map[string]any{"product_id": pizza.ID, "amount": 400, "percent": percent, "person": person})
	}
	k.expectLevels(t, "eaten once", "Pizza out")
	for _, e := range k.entries(t) {
		if want := map[string]string{"person1": "250 g 360", "person2": "150 g 216"}[e.Person]; fmt.Sprintf("%s %.0f", e.Amount, e.Kcal) != want {
			t.Errorf("%s = %s %.0f, want %s", e.Person, e.Amount, e.Kcal, want)
		}
	}
}

func TestTheAppDividesASharedDish(t *testing.T) {
	k := start(t)
	doner := map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 800, "protein": 45, "fat": 40, "carbs": 65}, "source": "estimate", "confidence": 70}
	doner["date"], doner["meal"] = today, "lunch"
	for person, percent := range map[string]float64{"person1": 70, "person2": 30} {
		doner["person"], doner["percent"] = person, percent
		stored := call[domain.MacroEntry](t, k, http.MethodPost, "/api/macros/diary", doner) // the assistant answers with these numbers
		if stored.ID == 0 || math.Round(stored.Kcal) != 8*percent || stored.Person != person {
			t.Errorf("stored = %+v", stored)
		}
	}
	got := map[string]domain.MacroEntry{}
	for _, e := range k.entries(t) {
		got[e.Person] = e
	}
	if me, wife := got["person1"], got["person2"]; math.Round(me.Kcal) != 560 || math.Round(wife.Kcal) != 240 || me.Amount != "70%" || wife.Source != "estimate" || sure(wife.Origin) != 70 {
		t.Errorf("me = %+v, wife = %+v", me, wife)
	}
	k.correct(t, got["person1"].ID, map[string]any{"times": 0.5})
	if e := k.entries(t); e[0].Amount != "35%" && e[1].Amount != "35%" {
		t.Errorf("diary = %+v, want 35%%", e)
	}
}

func TestAnotherPortionKeepsTheSource(t *testing.T) {
	k := start(t)
	cheese := k.addProduct(t, measured("Cheese", "g", 500, 0))
	half := map[string]any{"kcal": 500, "protein": 30, "fat": 20, "carbs": 50}
	k.log(t, map[string]any{"name": "Döner", "macros": half, "source": "estimate", "confidence": 70})
	k.log(t, map[string]any{"name": "Döner", "macros": half, "source": "estimate", "confidence": 70, "person": "person2"})
	k.log(t, map[string]any{"product_id": cheese.ID, "amount": 100})
	list := k.entries(t)
	mine, hers, slice := list[0].ID, list[1].ID, list[2].ID
	show := func() string {
		var out []string
		for _, e := range k.entries(t) {
			out = append(out, strings.Join(strings.Fields(fmt.Sprintf("%s %s %.0f %s %d", e.Person, e.Amount, e.Kcal, e.Source, sure(e.Origin))), " "))
		}
		return strings.Join(out, "; ")
	}

	k.correct(t, mine, map[string]any{"times": 1.4, "amount": "70%"}) // 70 to 30 instead of half and half
	k.correct(t, hers, map[string]any{"times": 0.6})
	k.correct(t, slice, map[string]any{"times": 1.5, "meal": "dinner"})
	if got := show(); got != "person1 70% 700 estimate 70; person2 300 estimate 70; person1 150 g 216 manual 100" {
		t.Errorf("diary = %s", got)
	}
	k.expectLevels(t, "one and a half slices", "Cheese have, 350 g")
	k.correct(t, slice, map[string]any{"times": 0.5})
	k.expectLevels(t, "a smaller slice", "Cheese have, 425 g")

	k.correct(t, mine, map[string]any{"macros": map[string]any{"kcal": 800, "protein": 42, "fat": 28, "carbs": 70}}) // somebody knows better
	k.correct(t, hers, map[string]any{"amount": "1/3"})
	k.correct(t, hers, map[string]any{"times": 2})
	if got := show(); got != "person1 70% 800 manual 100; person2 1/3 × 2 600 estimate 70; person1 75 g 108 manual 100" {
		t.Errorf("diary = %s", got)
	}

	for name, change := range map[string]map[string]any{
		"both": {"times": 2, "macros": half}, "nothing left": {"times": 0}, "less than nothing": {"times": -1},
	} {
		if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", slice), change); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
}
