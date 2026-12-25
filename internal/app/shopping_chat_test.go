package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

const shoppingIntent = `{"kind":"shopping","text":""}`

func (k kitchen) need(t *testing.T, names ...string) map[string]int64 {
	t.Helper()
	for _, name := range names {
		call[any](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": name})
	}
	ids := map[string]int64{}
	for _, i := range k.shopping(t) {
		ids[i.Name] = i.ID
	}
	return ids
}

func TestBoughtEverythingExceptLemon(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Lemon", "out"))
	k.addProduct(t, product("Eggs", "out"))
	ids := k.need(t, "Eggs", "Lemon", "Miso")
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(
		`{"bought_ids":[%d,%d,999],"restock":[],"bought_extra":[],"add":[],"stock":[{"id":999,"level":"out"}]}`, ids["Eggs"], ids["Miso"]))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "bought everything except lemon")
	k.waitForMessage(t, "to 101: ✅ Bought: Miso, Eggs\nStill needed: Lemon")
	if got := k.stock(t); got != "Eggs have, Lemon out, Miso have" {
		t.Errorf("fridge = %q", got)
	}
	for _, want := range []string{"bought everything except lemon", `\"name\":\"Lemon\"`, `\"info\":\"out\"`} {
		if !strings.Contains(k.remote.gemini.asked, want) {
			t.Errorf("Gemini was not told %s", want)
		}
	}
	k.remote.telegram.receive(partnerB, "/list")
	k.waitForMessage(t, "to 102: Shopping list:\n• Lemon")
}

func TestRunningOutAndUnplannedShopping(t *testing.T) {
	k := start(t)
	milk := k.addProduct(t, product("Milk", "have"))
	rice := k.addProduct(t, product("Rice", "low"))
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[],"restock":[%d],
		"bought_extra":[{"name":"Basil","quantity":"","category":"produce"}],
		"add":[{"name":"Milk","quantity":"2 l","category":"dairy"}],"stock":[{"id":%d,"level":"out"}]}`, rice.ID, milk.ID))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "got rice and basil, but the milk is empty, get 2 l")
	k.waitForMessage(t, "✅ Bought: Rice, Basil\n🛒 Added to the list: Milk\n📉 Fridge: Milk: out\nStill needed: Milk")
	if got := k.stock(t); got != "Basil have, Milk out, Rice have" {
		t.Errorf("fridge = %q", got)
	}
	if list := k.shopping(t); len(list) != 1 || list[0].Quantity != "2 l" || list[0].ProductID == nil || *list[0].ProductID != milk.ID {
		t.Errorf("list = %+v", list)
	}

	k.remote.gemini.when("Update a household", `{"bought_ids":[],"restock":[],"bought_extra":[],"add":[],"stock":[]}`)
	k.remote.telegram.receive(partnerA, "bought nothing")
	k.waitForMessage(t, "I did not find anything to change")
}

func TestGeminiRepeatsItself(t *testing.T) {
	k := start(t)
	eggs := k.addProduct(t, product("Eggs", "out"))
	milk := k.addProduct(t, product("Milk", "low"))
	basil := k.addProduct(t, product("Basil", "out"))
	list := k.need(t, "Eggs", "Miso", "Lemon")
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[%d,%d],"restock":[%d,%d],
		"bought_extra":[{"name":"basil","quantity":"","category":"produce"},{"name":"Miso","quantity":"","category":"pantry"},
			{"name":"Foil","quantity":"","category":"other"},{"name":"foil","quantity":"","category":"other"}],
		"add":[],"stock":[{"id":%d,"level":"out"},{"id":%d,"level":"out"},{"id":%d,"level":"low"}]}`,
		list["Eggs"], list["Miso"], eggs.ID, milk.ID, eggs.ID, milk.ID, basil.ID))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "we were out of milk and eggs, so I got both, miso, foil and basil")
	k.waitForMessage(t, "to 101: ✅ Bought: Miso, Eggs, Basil, Milk, Foil\nStill needed: Lemon")
	if got := k.stock(t); got != "Basil have, Eggs have, Foil have, Milk have, Miso have" {
		t.Errorf("fridge = %q", got)
	}
}

func TestRecipesUseTheNamesOfTheFridge(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Bio Eier", "have"))
	k.remote.gemini.set(ramenJSON(t), nil)
	call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if !strings.Contains(k.remote.gemini.asked, "In the kitchen: Bio Eier.") {
		t.Error("Gemini does not know what is in the kitchen")
	}
}
