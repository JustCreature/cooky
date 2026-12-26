package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/service"
)

func product(name, stock string) map[string]any {
	return map[string]any{
		"name": name, "category": "protein", "stock_status": stock, "default_unit": "g",
		"kcal_100g": 144, "protein_100g": 15, "fat_100g": 8, "carbs_100g": 2,
	}
}

func (k kitchen) addProduct(t *testing.T, body map[string]any) domain.Product {
	t.Helper()
	return call[domain.Product](t, k, http.MethodPost, "/api/fridge/products", body)
}

// stock lists the fridge as "Name status, ...".
func (k kitchen) stock(t *testing.T) string {
	t.Helper()
	var out []string
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		out = append(out, p.Name+" "+p.StockStatus)
	}
	return strings.Join(out, ", ")
}

func (k kitchen) shopping(t *testing.T) []domain.ShoppingItem {
	t.Helper()
	return call[[]domain.ShoppingItem](t, k, http.MethodGet, "/api/shopping", nil)
}

func (k kitchen) buy(t *testing.T, name string) {
	t.Helper()
	for _, i := range k.shopping(t) {
		if i.Name == name && !i.IsBought {
			call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/shopping/%d", i.ID), map[string]any{"is_bought": true})
			return
		}
	}
	t.Fatalf("%s is not on the shopping list", name)
}

func TestProducts(t *testing.T) {
	k := start(t)
	tofu := product("Tofu", "have")
	tofu["barcode"] = "4012345678901"
	created := k.addProduct(t, tofu)
	path := fmt.Sprintf("/api/fridge/products/%d", created.ID)

	call[any](t, k, http.MethodPatch, path+"/stock", map[string]any{"stock_status": "low"})
	if got := k.stock(t); got != "Tofu low" {
		t.Errorf("stock = %q", got)
	}
	tofu["name"], tofu["default_unit"], tofu["grams_per_piece"] = "Firm tofu", "pcs", 200
	call[any](t, k, http.MethodPut, path, tofu)
	got := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[0]
	if got.Name != "Firm tofu" || got.GramsPerPiece == nil || *got.GramsPerPiece != 200 || got.Source != "manual" {
		t.Errorf("product = %+v", got)
	}

	same := product("Other tofu", "have")
	same["barcode"] = "4012345678901"
	eggs := product("Eggs", "have")
	eggs["default_unit"] = "pcs"
	heavy := product("Lead", "have")
	heavy["carbs_100g"] = 90
	for name, tc := range map[string]struct {
		body map[string]any
		code int
	}{
		"barcode in use": {same, 409}, "piece without weight": {eggs, 422}, "blank name": {product(" ", "have"), 422},
		"over 100 g": {heavy, 422}, "unknown stock level": {product("Milk", "300g"), 422},
	} {
		if code, body := k.send(t, http.MethodPost, "/api/fridge/products", tc.body); code != tc.code {
			t.Errorf("%s = %d %s, want %d", name, code, body, tc.code)
		}
	}
	call[any](t, k, http.MethodDelete, path, nil)
	if got := k.stock(t); got != "" {
		t.Errorf("after delete: %q", got)
	}
}

func TestBuyingRestocksTheFridge(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("eggs", "have")) // enough at home: not on the list
	noodles := k.addProduct(t, product("Ramen Noodles", "out"))
	k.remote.gemini.set(ramenJSON(t), nil)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if id := recipe.Ingredients[0].ProductID; id == nil || *id != noodles.ID {
		t.Errorf("noodles are not connected to the fridge: %+v", recipe.Ingredients[0])
	}
	k.plan(t, recipe, true)
	list := k.shopping(t)
	if len(list) != 1 || list[0].Name != "Ramen noodles" || list[0].Quantity != "200 g" || list[0].RecipeTitle != "Spicy Miso Ramen" {
		t.Fatalf("shopping list = %+v", list)
	}
	k.buy(t, "Ramen noodles")
	if got := k.stock(t); got != "eggs have, Ramen Noodles have" {
		t.Errorf("stock = %q", got)
	}

	call[any](t, k, http.MethodPatch, fmt.Sprintf("/api/shopping/%d", list[0].ID), map[string]any{"is_bought": false})
	if k.shopping(t)[0].IsBought {
		t.Error("the item was not put back")
	}
}

func TestBuyingSomethingNewCreatesAProduct(t *testing.T) {
	k := start(t)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	eggs := map[string]any{"name": "Eggs", "quantity": "10 pcs", "store_category": "protein"}
	call[any](t, k, http.MethodPost, "/api/shopping", eggs)
	call[any](t, k, http.MethodPost, "/api/shopping", eggs) // tapped twice
	call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": "Foil"})
	if n := len(k.shopping(t)); n != 2 {
		t.Fatalf("%d items on the list, want 2", n)
	}
	k.buy(t, "Eggs")
	products := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)
	if len(products) != 1 || products[0].Source != "shopping" || products[0].Category != "protein" {
		t.Fatalf("products = %+v", products)
	}
	got := call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	if id := got.Ingredients[1].ProductID; id == nil || *id != products[0].ID {
		t.Errorf("the recipe does not know the new product: %+v", got.Ingredients)
	}
	known := product("Eggs", "have")
	for _, source := range []string{"shopping", "estimate", ""} { // still unknown, estimated, typed
		known["source"] = source
		if source == "" {
			delete(known, "source")
			source = "manual"
		}
		call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", products[0].ID), known)
		if p := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[0]; p.Source != source {
			t.Errorf("source = %q, want %q", p.Source, source)
		}
	}

	call[any](t, k, http.MethodPost, "/api/shopping/clear-bought", nil)
	if list := k.shopping(t); len(list) != 1 || list[0].Name != "Foil" {
		t.Errorf("list after clearing = %+v", list)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/shopping/%d", k.shopping(t)[0].ID), nil)
	if code, _ := k.send(t, http.MethodPatch, "/api/shopping/99", map[string]any{"is_bought": true}); code != 404 {
		t.Errorf("unknown item = %d, want 404", code)
	}
}

func TestRenamingAProductConnectsWhatWaitedForIt(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, product("Eier", "out"))
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": "Eggs"})
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", eggs.ID), product("eggs", "out"))

	recipe = call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	if id := recipe.Ingredients[1].ProductID; id == nil || *id != eggs.ID {
		t.Errorf("the recipe does not know the product: %+v", recipe.Ingredients)
	}
	if id := k.shopping(t)[0].ProductID; id == nil || *id != eggs.ID {
		t.Errorf("the shopping list does not know the product: %+v", k.shopping(t))
	}
}

// Several items are only bought at once from the chat, so this test calls the service.
func TestBuyingTheSameNewThingTwice(t *testing.T) {
	k := start(t)
	fridge := service.NewFridge(repo.NewProducts(k.conn), repo.NewShopping(k.conn), service.NewUploads(k.dir, repo.NewSystem(k.conn), k.clock.Now), service.NewMatcher(nil), k.hub, k.clock.Now)
	for _, item := range []domain.ShoppingItem{{Name: "Eggs", Quantity: "2 pcs"}, {Name: "eggs", Quantity: "4 pcs"}, {Name: "Miso"}} {
		if err := fridge.AddToList(t.Context(), item); err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	for _, i := range k.shopping(t) {
		ids = append(ids, i.ID)
	}
	if err := fridge.Buy(t.Context(), ids...); err != nil {
		t.Fatal(err)
	}
	if got := k.stock(t); got != "Eggs have, Miso have" {
		t.Errorf("stock = %q", got)
	}
	for _, i := range k.shopping(t) {
		if !i.IsBought || i.ProductID == nil {
			t.Errorf("item = %+v, want it bought and connected", i)
		}
	}
}

// The confidence of Open Food Facts follows from the values, whatever a caller says.
func TestFactsAreRatedByTheServer(t *testing.T) {
	k := start(t)
	body := product("Tofu", "have") // 144 kcal from 15 g protein, 8 g fat, 2 g carbs
	body["source"] = "off"
	tofu := k.addProduct(t, body)
	if sure(tofu.Origin) != 95 {
		t.Errorf("without a rating = %+v, want 95", tofu.Origin)
	}
	body["kcal_100g"], body["confidence"] = 600, 100
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", tofu.ID), body)
	if got := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[0]; sure(got.Origin) != 60 {
		t.Errorf("values that do not add up = %+v, want 60", got.Origin)
	}
}
