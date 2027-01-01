package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/JustCreature/cooky/internal/domain"
)

const cakeName = "Gut&Günstig Zitronenkuchen"

// explain lets Gemini say what a product is.
func (k kitchen) explain(t *testing.T, id int64, info string) {
	t.Helper()
	k.remote.gemini.when("by the names on their packages", fmt.Sprintf(`{"products":[{"id":%d,"info":%q},{"id":999,"info":"made up"}]}`, id, info))
	if err := k.app.Explain(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// "Add Zitronenkuchen to lunch" and "add lime cake to lunch" are about the same cake.
func TestProductsKeepTheirNameAndAreKnownInOtherWords(t *testing.T) {
	k := start(t)
	cake := k.addProduct(t, product(cakeName, "have"))
	k.explain(t, cake.ID, "lemon cake, Zitronenkuchen")
	if got := k.known(t, cakeName); got.Info != "lemon cake, Zitronenkuchen" {
		t.Errorf("product = %+v, want its name and what it is", got)
	}
	k.remote.gemini.set("", nil)
	if err := k.app.Explain(t.Context()); err != nil || k.remote.gemini.questions() != 0 {
		t.Errorf("explained again: %d questions, %v", k.remote.gemini.questions(), err)
	}

	k.speak(t, "de") // then it needs other words
	k.explain(t, cake.ID, "Zitronenkuchen, Kuchen")
	if !strings.Contains(k.remote.gemini.askedAbout("by the names on their packages"), "simple name in German") {
		t.Error("asked for the wrong language")
	}
	body := product(cakeName, "low")
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", cake.ID), body)
	if got := k.known(t, cakeName); got.Info != "Zitronenkuchen, Kuchen" {
		t.Errorf("product = %+v, want the same words for the same name", got)
	}
	body = product("Marmorkuchen", "have")
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", cake.ID), body) // now it is something else
	if got := k.known(t, "Marmorkuchen"); got.Info != "" {
		t.Errorf("renamed product = %+v, want nothing about the lemon cake", got)
	}
	k.explain(t, cake.ID, "Marmorkuchen, Rührkuchen")
	if got := k.known(t, "Marmorkuchen"); got.Info != "Marmorkuchen, Rührkuchen" {
		t.Errorf("renamed product = %+v", got)
	}

	k.remote.gemini.set("", down(503))
	k.addProduct(t, product("Magerquark", "have"))
	if err := k.app.Explain(t.Context()); err == nil {
		t.Error("no error, although Gemini did not answer")
	}
	var about string // it stays empty, so that somebody asks again
	if err := k.conn.QueryRowContext(t.Context(), "SELECT info_about FROM fridge_products WHERE name = 'Magerquark'").Scan(&about); err != nil || about != "" {
		t.Errorf("explained without an answer: %q, %v", about, err)
	}
}

func TestAnEmptyAnswerDoesNotExplainManyProducts(t *testing.T) {
	k := start(t)
	k.addProduct(t, product(cakeName, "have"))
	k.addProduct(t, product("Magerquark", "have"))
	const question = "by the names on their packages"
	k.remote.gemini.when(question, `{"products":[]}`)
	if err := k.app.Explain(t.Context()); err == nil {
		t.Error("no error, although Gemini has explained nothing")
	}
	k.remote.gemini.when(question, `{"products":[{"id":1,"info":"lemon cake"}]}`)
	if err := k.app.Explain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := k.known(t, cakeName); got.Info != "lemon cake" {
		t.Errorf("product = %+v, want it to be explained later", got)
	}
	k.remote.gemini.set("", nil)
	if err := k.app.Explain(t.Context()); err != nil || k.remote.gemini.questions() != 0 {
		t.Errorf("the one without an answer is asked about forever: %d questions, %v", k.remote.gemini.questions(), err)
	}
}

func TestAModelThatWantsNoNamesStillTalks(t *testing.T) {
	k := start(t)
	k.addProduct(t, product(ramen["title"].(string), "have")) // a product with the name of a recipe
	call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	var setups []string
	talks := talker(t, func(gemini *geminiLine) {
		setups = append(setups, gemini.setup)
		gemini.send(goodbye)
	})
	picky := true
	k.remote.live = func(w http.ResponseWriter, r *http.Request) {
		if !picky {
			talks(w, r)
			return
		}
		picky = false
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		line := &geminiLine{t: t, conn: conn}
		setups = append(setups, line.hear("setup"))
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInvalidFramePayloadData, "Request contains an invalid argument."))
	}
	for range 2 {
		conn, _ := k.converse(t, false, k.URL)
		if got := happenings(t, conn); got != "ready\nend" {
			t.Errorf("events = %s, want a conversation", got)
		}
	}
	if len(setups) != 3 {
		t.Fatalf("%d connections, want one more for the first conversation only", len(setups))
	}
	_, names, _ := strings.Cut(setups[0], `"customVocabulary":[`)
	if names, _, _ = strings.Cut(names, "]"); names != `"Jay","`+ramen["title"].(string)+`"` {
		t.Errorf("vocabulary = %s, want every name once", names)
	}
	for _, setup := range setups[1:] {
		if strings.Contains(setup, "customVocabulary") || !strings.Contains(setup, "models/talker") {
			t.Errorf("setup = %.300s, want the same model without the names", setup)
		}
	}
}

func TestTheVoiceKnowsTheNamesOfTheKitchen(t *testing.T) {
	k := start(t)
	cake := k.addProduct(t, product(cakeName, "have"))
	k.explain(t, cake.ID, "lemon cake")
	k.addProduct(t, product("Magerquark", "out"))
	call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.log(t, map[string]any{"product_id": cake.ID, "amount": 80})
	k.log(t, map[string]any{"product_id": cake.ID, "amount": 120, "meal": "dinner"})
	k.log(t, map[string]any{"product_id": cake.ID, "amount": 10, "meal": "dinner", "person": "person2"}) // the same meal
	k.log(t, map[string]any{"name": "Croissant", "macros": map[string]any{"kcal": 230, "protein": 5, "fat": 12, "carbs": 26}})

	knows := func(where, question string) {
		t.Helper()
		for _, part := range []string{"(lemon cake)", "They live in Germany", "Magerquark", "Spicy Miso Ramen", "2 meals, the last time 10 g", "that they had before", "- Croissant"} {
			if !strings.Contains(question, part) {
				t.Errorf("%s: %q is missing", where, part)
			}
		}
		if strings.Contains(question, "- Croissant, 1 meals") {
			t.Errorf("%s: one croissant is no habit", where)
		}
	}
	k.remote.live = talker(t, func(gemini *geminiLine) {
		knows("conversation", gemini.setup)
		if _, words, _ := strings.Cut(gemini.setup, `"customVocabulary":[`); !strings.Contains(words, "Zitronenkuchen") || !strings.Contains(words, `"Jay"`) || !strings.Contains(words, "Croissant") {
			t.Errorf("the words that it listens for = %.300s", words)
		}
		gemini.send(goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	happenings(t, conn)
	k.remote.gemini.when("They said: I had the cake", `{"kind":"answer","text":"Enjoy!"}`)
	k.say(t, "I had the cake")
	knows("one sentence", k.remote.gemini.askedAbout("I had the cake"))
}

func TestPeopleChooseTheNameOfTheAssistant(t *testing.T) {
	k := start(t)
	name := func() string {
		return call[domain.Settings](t, k, http.MethodGet, "/api/settings", nil).Assistant
	}
	if got := name(); got != "Jay" {
		t.Errorf("name = %q, want Jay", got)
	}
	call[any](t, k, http.MethodPut, "/api/settings", map[string]any{"language": "en", "assistant_name": " Küchen-Max "})
	k.speak(t, "en") // does not change it
	if got := name(); got != "Küchen-Max" {
		t.Errorf("name = %q, want the new one", got)
	}
	if code, _ := k.send(t, http.MethodPut, "/api/settings", map[string]any{"language": "en", "assistant_name": "J."}); code != 422 {
		t.Errorf("a letter as a name = %d, want 422", code)
	}

	k.remote.gemini.pick("Jay", "private talk")
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("Jay is a friend of mine."), said("Nice."), finished, heard("Hey, küchen max: two eggs?"), said("Six minutes."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	if got, want := happenings(t, conn), "ready\nheard Hey, küchen max: two eggs?\nsaid Six minutes.\nsound 3\nfinished\nend"; got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
}
