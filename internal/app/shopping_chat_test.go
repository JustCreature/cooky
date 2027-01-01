package app_test

import (
	"net/http"
	"strings"
	"testing"
)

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
	k.need(t, "Eggs", "Lemon", "Miso")
	k.operate(does(t, "", "", `shopping {"bought":[{"name":"Eggs","amount":""},{"name":"Miso","amount":""}]}`))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "bought everything except lemon")
	k.waitForMessage(t, "to 101: Bought: Miso, Eggs.\n\nSend me photos of what you bought")
	if got := k.stock(t); got != "Eggs have, Lemon out, Miso have" {
		t.Errorf("fridge = %q", got)
	}
	for _, want := range []string{"bought everything except lemon", "Lemon | out", "Shopping list: "} {
		if !strings.Contains(k.seen(), want) {
			t.Errorf("Gemini was not told %s", want)
		}
	}
	k.remote.telegram.receive(partnerB, "/list")
	k.waitForMessage(t, "to 102: Shopping list:\n• Lemon")
}

func TestRunningOutAndUnplannedShopping(t *testing.T) {
	k := start(t)
	milk := k.addProduct(t, product("Milk", "have"))
	k.addProduct(t, product("Rice", "low"))
	k.operate(does(t, "", "", `shopping {"bought":[{"name":"Rice","amount":""},{"name":"Basil","amount":"","category":"produce"}],"need":[{"name":"Milk","amount":"2 l","category":"dairy"}],"out":["Milk"]}`),
		does(t, "", "", `shopping {}`))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "got rice and basil, but the milk is empty, get 2 l")
	k.waitForMessage(t, "to 101: On the shopping list: Milk. Bought: Rice, Basil. Fridge: Milk: out.")
	if got := k.stock(t); got != "Basil have, Milk out, Rice have" {
		t.Errorf("fridge = %q", got)
	}
	if list := k.shopping(t); len(list) != 1 || list[0].Quantity != "2 l" || list[0].ProductID == nil || *list[0].ProductID != milk.ID {
		t.Errorf("list = %+v", list)
	}

	k.remote.telegram.receive(partnerA, "bought nothing")
	k.waitForMessage(t, "I found nothing to change on the shopping list")
}

func TestGeminiRepeatsItself(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Eggs", "out"))
	k.addProduct(t, product("Milk", "low"))
	k.addProduct(t, product("Basil", "out"))
	k.need(t, "Eggs", "Miso", "Lemon")
	k.operate(does(t, "", "", `shopping {"bought":[{"name":"Eggs","amount":""},{"name":"Miso","amount":""},{"name":"milk","amount":""},{"name":"basil","amount":""},{"name":"Miso","amount":""},{"name":"Foil","amount":""},{"name":"foil","amount":""}],"out":["Milk","Eggs"]}`))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "we were out of milk and eggs, so I got both, miso, foil and basil")
	k.waitForMessage(t, "to 101: Bought: Miso, Eggs, Basil, Milk, Foil.")
	if got := k.stock(t); got != "Basil have, Eggs have, Foil have, Milk have, Miso have" {
		t.Errorf("fridge = %q", got)
	}
}
