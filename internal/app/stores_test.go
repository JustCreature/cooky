package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestLongAisleNames(t *testing.T) {
	k := start(t)
	store := call[domain.Store](t, k, http.MethodPost, "/api/stores", map[string]any{"name": "REWE"}).ID
	for sign, want := range map[string]string{
		"4 Nudeln, Reis, Couscous und Soßen aus aller Welt, Öl, Essig und Gewürze": "4 Nudeln, Reis, Couscous und Soßen aus aller Welt, Öl, Essig",
		strings.Repeat("ß", 70): strings.Repeat("ß", 60),
	} {
		k.remote.gemini.set(fmt.Sprintf(`{"name":%q,"goods":"","found":true}`, sign), nil)
		path := fmt.Sprintf("/api/stores/%d/aisles", store)
		if aisle := call[domain.Aisle](t, k, http.MethodPost, path, map[string]any{"photo": photo(t, "")}); aisle.Name != want {
			t.Errorf("name = %q, want %q", aisle.Name, want)
		}
	}
}

func TestRoutesWhileGeminiIsThinking(t *testing.T) {
	k := start(t)
	k.need(t, "Lemon")
	// addFruit adds an aisle and makes Gemini put the lemon there.
	addFruit := func(store int64, name string) {
		k.addAisle(t, store, map[string]any{"name": name})
		for _, s := range call[[]domain.Store](t, k, http.MethodGet, "/api/stores", nil) {
			if s.ID == store {
				k.remote.gemini.when(name, fmt.Sprintf(`{"places":[{"item":1,"aisle":%d}]}`, s.Aisles[len(s.Aisles)-1].ID))
			}
		}
	}
	edeka := call[domain.Store](t, k, http.MethodPost, "/api/stores", map[string]any{"name": "Edeka"}).ID
	rewe := call[domain.Store](t, k, http.MethodPost, "/api/stores", map[string]any{"name": "REWE"}).ID
	addFruit(edeka, "Green corner")
	addFruit(rewe, "Fruit")
	if got := k.route(t, edeka); got != "Green corner: Lemon" {
		t.Fatalf("Edeka = %q", got)
	}

	k.remote.gemini.gate = make(chan struct{})
	release := sync.OnceFunc(func() { close(k.remote.gemini.gate) })
	defer release()
	screens := make(chan string, 2)
	for range cap(screens) {
		go func() { screens <- k.route(t, rewe) }()
	}
	eventually(t, "the question", func() bool { return k.remote.gemini.waiting.Load() > 0 })
	time.Sleep(50 * time.Millisecond) // the other screen would ask now
	if n := k.remote.gemini.waiting.Load(); n != 1 {
		t.Errorf("%d questions at the same time, want 1", n)
	}
	if got := k.route(t, edeka); got != "Green corner: Lemon" { // everything is known, so this does not wait
		t.Errorf("Edeka = %q", got)
	}

	// The answer will be about the old map, so Gemini has to be asked again.
	old := call[[]domain.Store](t, k, http.MethodGet, "/api/stores", nil)[1].Aisles[0].ID
	addFruit(rewe, "Citrus hall")
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/stores/%d/aisles/%d", rewe, old), nil)
	release()
	for range cap(screens) {
		if got := <-screens; got != "Citrus hall: Lemon" {
			t.Errorf("REWE = %q", got)
		}
	}
	if n := len(k.remote.gemini.models); n != 3 {
		t.Errorf("%d questions, want one for Edeka and two for REWE", n)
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
	k.remote.gemini.set("", map[string]int{"fast": 503})
	k.remote.telegram.receive(partnerA, "/list Edeka")
	k.waitForMessage(t, "to 101: Somewhere else\n• Milk\n\nGemini is busy")
	k.remote.gemini.set(`{"places":[{"item":1,"aisle":1}]}`, nil)
	k.remote.telegram.receive(partnerA, "/list\nedeka")
	k.waitForMessage(t, "to 101: Dairy\n• Milk")
	k.remote.telegram.receive(partnerA, "/list")
	k.waitForMessage(t, "to 101: Shopping list:\n• Milk")
	k.remote.gemini.set(`{"name":"","goods":"","found":false}`, nil)
	k.remote.telegram.send(partnerA, map[string]any{"caption": "/aisle Edeka", "photo": picture})
	k.waitForMessage(t, "does not show an aisle")
}

func TestAislesFromTelegramKeepTheirOrder(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"name":"Shelf","goods":"","found":true}`, nil)
	k.remote.gemini.gate = make(chan struct{})
	release := sync.OnceFunc(func() { close(k.remote.gemini.gate) })
	defer release()
	picture := []any{map[string]any{"file_id": "photo"}}
	k.remote.telegram.send(partnerA, map[string]any{"caption": "/aisle@KitchenBot\nREWE", "photo": picture, "media_group_id": "7"})
	for range 3 { // only the first photo of an album has the caption
		k.remote.telegram.send(partnerA, map[string]any{"photo": picture, "media_group_id": "7"})
	}
	k.remote.telegram.send(partnerB, map[string]any{"caption": "/aisle Edeka", "photo": picture})
	k.remote.telegram.receive(partnerB, "/task Buy bags")
	k.runJobs(t)
	k.waitForMessage(t, "Buy bags") // more aisles than replies at a time do not block other messages
	eventually(t, "the first photo", func() bool { return k.remote.gemini.waiting.Load() > 0 })
	time.Sleep(50 * time.Millisecond) // the other photos would arrive now
	if n := k.remote.gemini.waiting.Load(); n != 1 {
		t.Errorf("%d photos at the same time, want 1", n)
	}
	release()
	k.waitForMessage(t, "Edeka, stop 1")
	var got []string
	for _, line := range strings.Split(k.remote.telegram.messages(), "\n") {
		if _, reply, ok := strings.Cut(line, ": "); ok && strings.Contains(reply, "Shelf") {
			got = append(got, strings.TrimSuffix(reply, ": Shelf. Send the next aisle when you get there."))
		}
	}
	if want := "REWE, stop 1; REWE, stop 2; REWE, stop 3; REWE, stop 4; Edeka, stop 1"; strings.Join(got, "; ") != want {
		t.Errorf("replies = %q", got)
	}
}

func TestStoreIsOnlyCreatedForAnAisle(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	photo := map[string]any{"caption": "/aisle Edeka", "photo": []any{map[string]any{"file_id": "photo"}}}
	k.remote.gemini.set(`{"name":"","goods":"","found":false}`, nil)
	k.remote.telegram.send(partnerA, photo)
	k.waitForMessage(t, "does not show an aisle")
	k.remote.gemini.set("", map[string]int{"fast": 503})
	k.remote.telegram.send(partnerA, photo)
	k.waitForMessage(t, "Gemini is overloaded")
	if stores := call[[]domain.Store](t, k, http.MethodGet, "/api/stores", nil); len(stores) != 0 {
		t.Errorf("stores = %+v, want none", stores)
	}
}
