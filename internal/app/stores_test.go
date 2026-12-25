package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// route returns the way through a store like "Fruit: Lemon, Lime | ? Candles".
func (k kitchen) route(t *testing.T, store int64) string {
	t.Helper()
	r := call[domain.Route](t, k, http.MethodGet, fmt.Sprintf("/api/stores/%d/route", store), nil)
	names := func(items []domain.ShoppingItem) string {
		var list []string
		for _, i := range items {
			list = append(list, i.Name)
		}
		return strings.Join(list, ", ")
	}
	var parts []string
	for _, stop := range r.Stops {
		parts = append(parts, stop.Aisle+": "+names(stop.Items))
	}
	if len(r.Others) > 0 {
		parts = append(parts, "? "+names(r.Others))
	}
	if r.Busy {
		parts = append(parts, "busy")
	}
	return strings.Join(parts, " | ")
}

func (k kitchen) addAisle(t *testing.T, store int64, body map[string]any) {
	t.Helper()
	call[domain.Aisle](t, k, http.MethodPost, fmt.Sprintf("/api/stores/%d/aisles", store), body)
}

func TestShoppingInWalkingOrder(t *testing.T) {
	k := start(t)
	store := call[domain.Store](t, k, http.MethodPost, "/api/stores", map[string]any{"name": "REWE"}).ID
	k.remote.gemini.when("one aisle or section", `{"name":"4 Pasta & Reis","goods":"pasta, rice","found":true}`)
	k.addAisle(t, store, map[string]any{"name": "Fruit"})
	k.addAisle(t, store, map[string]any{"photo": photo(t, "")})
	for _, name := range []string{"Spaghetti", "Lemon", "Candles"} { // the list is sorted by name: Candles, Lemon, Spaghetti
		k.need(t, name)
	}
	aisles := call[[]domain.Store](t, k, http.MethodGet, "/api/stores", nil)[0].Aisles
	if len(aisles) != 2 || aisles[1].Name != "4 Pasta & Reis" || aisles[1].Goods != "pasta, rice" || aisles[1].Photo == "" {
		t.Fatalf("aisles = %+v", aisles)
	}
	fruit, pasta := aisles[0].ID, aisles[1].ID

	k.remote.gemini.set("", map[string]int{"fast": 503})
	if got := k.route(t, store); got != "? Candles, Lemon, Spaghetti | busy" {
		t.Errorf("without Gemini = %q", got)
	}
	k.remote.gemini.set(fmt.Sprintf(`{"places":[{"item":1,"aisle":0},{"item":2,"aisle":%d},{"item":3,"aisle":%d},{"item":9,"aisle":%d}]}`, fruit, pasta, fruit), nil)
	want := "Fruit: Lemon | 4 Pasta & Reis: Spaghetti | ? Candles"
	if got := k.route(t, store); got != want {
		t.Errorf("route = %q, want %q", got, want)
	}
	k.remote.gemini.set("", map[string]int{"fast": 503}) // everything is known, so nobody asks Gemini
	call[any](t, k, http.MethodPost, fmt.Sprintf("/api/stores/%d/aisles/%d/up", store, pasta), nil)
	if got := k.route(t, store); got != "4 Pasta & Reis: Spaghetti | Fruit: Lemon | ? Candles" {
		t.Errorf("after moving the pasta = %q", got)
	}

	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/stores/%d/aisles/%d", store, fruit), nil)
	if got := k.route(t, store); !strings.HasSuffix(got, "busy") {
		t.Errorf("after the map changed = %q, want a new question", got)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/stores/%d", store), nil)
	if files, _ := os.ReadDir(filepath.Join(k.dir, "uploads")); len(files) != 0 {
		t.Errorf("%d pictures are left", len(files))
	}
	if code, _ := k.send(t, http.MethodGet, fmt.Sprintf("/api/stores/%d/route", store), nil); code != 404 {
		t.Errorf("route of a deleted store = %d, want 404", code)
	}
}

func TestStoreMapFromTelegram(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.gemini.set(`{"name":"Dairy","goods":"milk","found":true}`, nil)
	picture := []any{map[string]any{"file_id": "photo"}}
	k.remote.telegram.send(partnerA, map[string]any{"caption": "/aisle Edeka", "photo": picture})
	k.waitForMessage(t, "to 101: Edeka, stop 1: Dairy")
	k.need(t, "Milk")
	k.remote.gemini.set(`{"places":[{"item":1,"aisle":1}]}`, nil)
	k.remote.telegram.receive(partnerA, "/list edeka")
	k.waitForMessage(t, "to 101: Dairy\n• Milk")
	k.remote.telegram.receive(partnerA, "/list")
	k.waitForMessage(t, "to 101: Shopping list:\n• Milk")
	k.remote.gemini.set(`{"name":"","goods":"","found":false}`, nil)
	k.remote.telegram.send(partnerA, map[string]any{"caption": "/aisle Edeka", "photo": picture})
	k.waitForMessage(t, "does not show an aisle")
}
