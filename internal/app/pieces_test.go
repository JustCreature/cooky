package app_test

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// counted is a product of which 100 g have 200 kcal, weighed in g, with what is printed about its package. 0 means that it is not there.
func counted(name string, size, pieces, weight float64) map[string]any {
	p := measured(name, "g", size, size)
	p["kcal_100g"], p["protein_100g"], p["fat_100g"], p["carbs_100g"] = 200, 10, 8, 22
	if pieces > 0 {
		p["pieces_per_package"] = pieces
	}
	if weight > 0 {
		p["grams_per_piece"] = weight
	}
	return p
}

// sizes describes the package of a product as "400 g, 4 pcs, 100 g each".
func sizes(p domain.ProductDraft) string {
	show := func(v *float64) string {
		if v == nil {
			return "?"
		}
		return fmt.Sprint(*v)
	}
	return show(p.Package) + " " + p.DefaultUnit + ", " + show(p.Pieces) + " pcs, " + show(p.GramsPerPiece) + " g each"
}

// A box says "4 pieces, 400 g" and a bag "320 g (8 x 40 g)". The app knew only the grams, so a recipe with one of each had no nutrition.
func TestARecipeCountsPiecesOfSomethingThatIsWeighed(t *testing.T) {
	k := start(t)
	k.addProduct(t, counted("Patties", 400, 4, 0))
	k.addProduct(t, counted("Wraps", 320, 0, 40))
	k.addProduct(t, counted("Cheese", 150, 0, 0))
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", map[string]any{
		"title": "Burger wrap", "servings": 1, "est_total_sec": 600, "steps": []map[string]any{{"title": "Fry", "text": "", "est_timer_sec": 0}},
		"ingredients": []map[string]any{
			{"name": "Patties", "amount": 1, "unit": "pcs", "store_category": "protein"},
			{"name": "Wraps", "amount": 2, "unit": "pcs", "store_category": "bakery"},
			{"name": "Cheese", "amount": 0.5, "unit": "pack", "store_category": "dairy"},
		},
	})
	if n := recipe.Nutrition; math.Round(n.Kcal) != 2*(100+80+75) || len(n.Missing) != 0 {
		t.Errorf("nutrition = %+v, want 255 g", n)
	}
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); !list[0].FromFridge || !list[0].HasNutrition {
		t.Errorf("recipe = %+v, want everything at home", list[0])
	}
	k.cook(t, recipe)
	call[any](t, k, http.MethodPost, "/api/cooking/used", map[string]any{"product_id": *recipe.Ingredients[1].ProductID, "amount": 1, "unit": "pcs"})
	k.expectDish(t, "one wrap more", "1 Fry idle 0 | Patties 100, Wraps 120, Cheese 75")
	call[any](t, k, http.MethodPost, "/api/cooking/finish", map[string]any{"outcome": "completed"})
	k.expectLevels(t, "cooked", "Cheese have, 75 g; Patties have, 300 g; Wraps have, 200 g")

	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/fridge/products/%d/stock", *recipe.Ingredients[0].ProductID), map[string]any{"quantity": 90})
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); list[0].FromFridge {
		t.Error("90 g are said to be enough for a patty of 100 g")
	}
	k.plan(t, recipe, true)
	if got := k.needs(t); got != "Patties 10 g (Burger wrap)" {
		t.Errorf("shopping list = %q", got)
	}
}

func TestPiecesAndPackagesInTheDiary(t *testing.T) {
	k := start(t)
	patties, cola := k.addProduct(t, counted("Patties", 400, 4, 0)), k.addProduct(t, measured("Cola", "ml", 990, 330))
	k.log(t, map[string]any{"product_id": patties.ID, "amount": 2, "unit": "pcs"})
	k.log(t, map[string]any{"product_id": cola.ID, "amount": 1, "unit": "pack", "person": "person2"})
	if got, want := k.diary(t), "person1 lunch Patties 2 pcs (200 g) 400\nperson2 lunch Cola 1 pack (330 ml) 475"; got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	k.expectLevels(t, "eaten", "Cola have, 660 ml; Patties have, 200 g")

	entry := k.entries(t)[0]
	if entry.ProductID == nil || *entry.ProductID != patties.ID || entry.Eaten != 200 {
		t.Errorf("entry = %+v, want its product and 200 g", entry)
	}
	k.correct(t, entry.ID, map[string]any{"quantity": 3, "unit": "pcs"})
	k.expectLevels(t, "it was one more", "Cola have, 660 ml; Patties low, 100 g")
	k.correct(t, entry.ID, map[string]any{"times": 0.5})
	if got := k.entries(t)[0]; got.Amount != "1.5 pcs (150 g)" || math.Round(got.Kcal) != 300 {
		t.Errorf("half of that = %s, %.0f kcal", got.Amount, got.Kcal)
	}
	k.correct(t, entry.ID, map[string]any{"quantity": 0.5, "unit": "pack"})
	k.correct(t, entry.ID, map[string]any{"quantity": 80}) // in g, like the product
	if got := k.entries(t)[0]; got.Amount != "80 g" || math.Round(got.Kcal) != 160 || got.Source != "manual" {
		t.Errorf("weighed = %+v", got)
	}
	k.expectLevels(t, "the fridge follows", "Cola have, 660 ml; Patties have, 320 g")

	k.log(t, map[string]any{"name": "Döner", "macros": map[string]any{"kcal": 700, "protein": 35, "fat": 30, "carbs": 70}})
	doner := k.entries(t)[2].ID
	for name, tc := range map[string]struct {
		id     int64
		change map[string]any
		text   string
	}{
		"nothing from the fridge": {doner, map[string]any{"quantity": 100}, "not from the fridge"},
		"two portions":            {entry.ID, map[string]any{"quantity": 100, "times": 2}, "leave out times"},
		"pieces of cola":          {k.entries(t)[1].ID, map[string]any{"quantity": 1, "unit": "pcs"}, "the weight of one piece of Cola"},
	} {
		if code, answer := k.send(t, http.MethodPatch, fmt.Sprintf("/api/macros/diary/%d", tc.id), tc.change); code != 422 || !strings.Contains(string(answer), tc.text) {
			t.Errorf("%s = %d %s", name, code, answer)
		}
	}
	bread := k.addProduct(t, product("Bread", "have"))
	body := map[string]any{"date": today, "person": "person1", "meal": "lunch", "product_id": bread.ID, "amount": 1, "unit": "pack"}
	if code, answer := k.send(t, http.MethodPost, "/api/macros/diary", body); code != 422 || !strings.Contains(string(answer), "what one package holds of Bread") {
		t.Errorf("a package of unknown size = %d %s", code, answer)
	}
}

// Two of the three give the third, whoever stores a product, and what somebody has just typed is never replaced by what was there.
func TestTheSizeOfAPackageAgrees(t *testing.T) {
	k := start(t)
	patties := k.addProduct(t, counted("Patties", 400, 4, 0))
	path := fmt.Sprintf("/api/fridge/products/%d", patties.ID)
	for _, step := range []struct {
		name                 string
		size, pieces, weight float64
		want                 string
	}{
		{"as it was", 400, 4, 100, "400 g, 4 pcs, 100 g each"},
		{"another weight was typed", 400, 4, 80, "400 g, 5 pcs, 80 g each"},
		{"other pieces were typed", 400, 8, 80, "400 g, 8 pcs, 50 g each"},
		{"another size was typed", 480, 8, 50, "480 g, 8 pcs, 60 g each"},
		{"size and weight were typed", 500, 8, 100, "500 g, 5 pcs, 100 g each"},
		{"pieces and weight were typed", 500, 4, 90, "360 g, 4 pcs, 90 g each"},
		{"nobody knows the size", 0, 4, 90, "360 g, 4 pcs, 90 g each"},
		{"the pieces were emptied", 360, 0, 90, "360 g, ? pcs, ? g each"},
		{"they are counted again", 360, 4, 0, "360 g, 4 pcs, 90 g each"},
		{"the weight was emptied", 360, 4, 0, "360 g, ? pcs, ? g each"},
		{"only one weighs 90 g", 360, 0, 90, "360 g, 4 pcs, 90 g each"},
		{"nothing is counted", 360, 0, 0, "360 g, ? pcs, ? g each"},
	} {
		body := counted("Patties", step.size, step.pieces, step.weight)
		call[any](t, k, http.MethodPut, path, body)
		if got := sizes(k.known(t, "Patties").ProductDraft); got != step.want {
			t.Errorf("%s: %s, want %s", step.name, got, step.want)
		}
	}
	eggs := k.addProduct(t, func() map[string]any {
		p := measured("Eggs", "pcs", 6, 0)
		p["pieces_per_package"] = 10
		return p
	}())
	if got := sizes(eggs.ProductDraft); got != "10 pcs, 10 pcs, 60 g each" {
		t.Errorf("eggs = %s", got)
	}
}

func TestANewPackageKeepsWhatIsKnownAboutThePieces(t *testing.T) {
	k := start(t)
	k.addProduct(t, counted("Patties", 400, 4, 0))
	scanned := func(size, pieces, weight float64) string {
		body := counted("Patties", size, pieces, weight)
		body["source"], body["confidence"] = "label", 90
		return sizes(k.addProduct(t, body).ProductDraft)
	}
	if got := scanned(400, 0, 0); got != "400 g, 4 pcs, 100 g each" {
		t.Errorf("without the pieces = %s", got)
	}
	if got := sizes(k.addProduct(t, counted("Patties", 400, 0, 0)).ProductDraft); got != "400 g, 4 pcs, 100 g each" { // typed, but not emptied
		t.Errorf("added by hand without the pieces = %s", got)
	}
	if got := scanned(800, 0, 0); got != "800 g, 8 pcs, 100 g each" {
		t.Errorf("a larger package = %s", got)
	}
	if got := scanned(500, 4, 0); got != "500 g, 4 pcs, 125 g each" {
		t.Errorf("other patties = %s", got)
	}
	k.expectLevels(t, "five packages", "Patties have, 2.5 kg")
}

func TestPiecesFromANewPackage(t *testing.T) {
	k := start(t)
	wraps := map[string]any{"amount": 2, "unit": "pcs", "whole_package": 320, "pieces_per_package": 8}
	if code, answer := k.eatPackage(t, "Wraps", unknownCode, true, wraps); code != http.StatusCreated || !strings.Contains(answer, `"amount":"2 pcs (80 g)"`) {
		t.Fatalf("two wraps = %d %s", code, answer)
	}
	k.expectLevels(t, "the rest", "Wraps have, 240 g")
	if got := sizes(k.known(t, "Wraps").ProductDraft); got != "320 g, 8 pcs, 40 g each" {
		t.Errorf("wraps = %s", got)
	}
	// The pieces are news for a product that is there already.
	k.addProduct(t, counted("Buns", 300, 0, 0))
	if code, answer := k.eatPackage(t, "Buns", "", true, map[string]any{"amount": 1, "unit": "pcs", "whole_package": 300, "pieces_per_package": 6}); code != http.StatusCreated {
		t.Fatalf("a bun = %d %s", code, answer)
	}
	if got := sizes(k.known(t, "Buns").ProductDraft); got != "300 g, 6 pcs, 50 g each" {
		t.Errorf("buns = %s", got)
	}
}

func TestBuyingPackages(t *testing.T) {
	k := start(t)
	k.addProduct(t, counted("Patties", 400, 4, 0))
	k.addProduct(t, measured("Eggs", "pcs", 2, 10))
	for name, quantity := range map[string]string{"Patties": "2 packs", "Eggs": "2 Packungen"} {
		call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": name, "quantity": quantity})
		k.buy(t, name)
	}
	k.expectLevels(t, "two packages of both", "Eggs have, 22 pcs; Patties have, 1.2 kg")
}

func TestPackagesInANote(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	noodles := k.addProduct(t, counted("Noodles", 200, 0, 0))
	id := k.improvise(t, "Noodle soup")
	k.notes(t, id, "two packages of the noodles", "", fmt.Sprintf("0 %d Noodles add 2 pack two packages", noodles.ID))
	if i := k.improvisation(t, id); i.Ingredients[0].Quantity() != "2 pack" || math.Round(i.Nutrition.Kcal) != 800 {
		t.Errorf("in the dish = %+v, %.0f kcal", i.Ingredients, i.Nutrition.Kcal)
	}
}
