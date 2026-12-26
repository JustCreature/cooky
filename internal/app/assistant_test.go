package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// geminiFake answers like the Gemini API and remembers the last request.
type geminiFake struct {
	mu     sync.Mutex
	answer string
	broken map[string]int    // model name to HTTP status
	delays map[string]string // model name to how long it asks to wait
	asked  string
	all    []string // every question
	models []string
	reply  func(question string) string // decides first; an empty answer leaves it to the rest
	script map[string]string            // answers for requests that contain a text, before the general answer
	gate   chan struct{}                // when set, answers wait until it is closed

	waiting atomic.Int32 // requests at the gate
}

func (g *geminiFake) set(answer string, broken map[string]int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answer, g.broken, g.models, g.script = answer, broken, nil, nil
}

// when makes Gemini give this answer to requests that contain the text.
func (g *geminiFake) when(part, answer string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.script == nil {
		g.script = map[string]string{}
	}
	g.script[part] = answer
}

// askedAbout returns the last question that contains a text.
func (g *geminiFake) askedAbout(part string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, question := range slices.Backward(g.all) {
		if strings.Contains(question, part) {
			return question
		}
	}
	return ""
}

// questions returns how often any model was asked since the last call of set.
func (g *geminiFake) questions() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.models)
}

func (g *geminiFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.gate != nil {
		g.waiting.Add(1)
		<-g.gate
		g.waiting.Add(-1)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	model, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/models/"), ":")
	g.models = append(g.models, model)
	body, _ := io.ReadAll(r.Body)
	g.asked = string(body)
	g.all = append(g.all, g.asked)
	w.Header().Set("Content-Type", "application/json")
	if status := g.broken[model]; status != 0 {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":{"code":%d,"message":"no","details":[{"retryDelay":%q}]}}`, status, g.delays[model])
		return
	}
	answer := g.answer
	for part, scripted := range g.script {
		if strings.Contains(g.asked, part) {
			answer = scripted
		}
	}
	if g.reply != nil {
		if own := g.reply(g.asked); own != "" {
			answer = own
		}
	}
	if answer == blocked {
		_, _ = io.WriteString(w, `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{
		"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": answer}}},
	}}})
}

// blocked as an answer means that Gemini refuses the question.
const blocked = "blocked"

func ramenJSON(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(ramen)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

var wish = map[string]any{"wish": "I want to cook ramen"}

func TestGeneratedRecipeFillsTheShoppingList(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if recipe.Title != "Spicy Miso Ramen" || len(recipe.Steps) != 3 || recipe.Steps[2].StepNum != 3 {
		t.Errorf("recipe = %+v", recipe)
	}
	var list string
	if err := k.conn.QueryRowContext(t.Context(),
		"SELECT group_concat(name || ' ' || quantity_text, ', ') FROM shopping_items WHERE recipe_id = ? AND is_bought = 0", recipe.ID).
		Scan(&list); err != nil {
		t.Fatal(err)
	}
	if list != "Ramen noodles 200 g, Eggs 2 pcs" {
		t.Errorf("shopping list = %q", list)
	}
}

func TestGeminiFallsBackToTheNextModel(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), map[string]int{"first": 429})
	call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if last := k.remote.gemini.models[len(k.remote.gemini.models)-1]; last != "second" {
		t.Errorf("answered by %q, want second", last)
	}

	k.remote.gemini.set("", map[string]int{"first": 429, "second": 429})
	if code, body := k.do(t, http.MethodPost, "/api/recipes/generate", nil); code != 422 && code != 400 {
		t.Errorf("without a wish = %d %v", code, body)
	}
	if code, body := k.send(t, http.MethodPost, "/api/recipes/generate", wish); code != 503 || !strings.Contains(string(body), "overloaded") {
		t.Errorf("all models down = %d %s, want 503", code, body)
	}
}

func TestModelsAreAskedAgainWhenTheyAreReady(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", map[string]int{"first": 429, "second": 429})
	k.remote.gemini.delays = map[string]string{"first": "0.8s", "second": "0.1s"}
	began := time.Now()
	if code, _ := k.send(t, http.MethodPost, "/api/recipes/generate", wish); code != 503 {
		t.Errorf("code = %d, want 503", code)
	}
	if got := strings.Join(k.remote.gemini.models, " "); got != "first second second first" {
		t.Errorf("asked %s", got)
	}
	if took := time.Since(began); took < 800*time.Millisecond {
		t.Errorf("the first model was asked again after %s, it wanted 800 ms", took)
	}
}

func TestUnusableAnswersCreateNothing(t *testing.T) {
	k := start(t)
	for name, answer := range map[string]string{
		"not JSON": "Sure! Here is a recipe",
		"no steps": `{"title":"Air","servings":2,"steps":[],"ingredients":[]}`,
		"bad unit": `{"title":"Soup","servings":2,"steps":[{"title":"Cook"}],"ingredients":[{"name":"Stock","amount":2,"unit":"cups"}]}`,
		"nameless": `{"title":"Soup","servings":2,"steps":[{"title":"Cook"},{"title":" ","text":"Season."}],"ingredients":[]}`,
	} {
		k.remote.gemini.set(answer, nil)
		if code, body := k.send(t, http.MethodPost, "/api/recipes/generate", wish); code < 400 {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); len(list) != 0 {
		t.Errorf("recipes = %+v, want none", list)
	}
}

func TestNamesFromGeminiAreCleaned(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"title":"Soup","servings":2,"steps":[{"title":" Cook "}],"ingredients":[
		{"name":" Stock ","amount":500,"unit":"ml"},{"name":" ","amount":0,"unit":""}]}`, nil)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if recipe.Steps[0].Title != "Cook" || len(recipe.Ingredients) != 1 || recipe.Ingredients[0].Name != "Stock" {
		t.Errorf("recipe = %+v", recipe)
	}
}

func TestStoppingTheServerEndsRecipesInProgress(t *testing.T) {
	k := start(t)
	k.remote.gemini.gate = make(chan struct{})
	defer close(k.remote.gemini.gate)
	time.AfterFunc(100*time.Millisecond, k.stop)
	if code, body := k.send(t, http.MethodPost, "/api/recipes/generate", wish); code != 500 {
		t.Errorf("got %d %s, want 500", code, body)
	}
}

func TestAskKnowsTheRecipeAndTheCurrentStep(t *testing.T) {
	k := start(t)
	k.addProduct(t, product("Tofu", "have"))
	k.addProduct(t, product("Miso", "out"))
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.cook(t, recipe)
	k.timer(t, 1, "done", 0)
	k.timer(t, 2, "start", 0)

	k.remote.gemini.set("Add hot water.", nil)
	path := fmt.Sprintf("/api/recipes/%d", recipe.ID)
	answer := call[map[string]string](t, k, http.MethodPost, path+"/ask", map[string]any{"messages": []map[string]string{
		{"role": "user", "text": "Hi"}, {"role": "assistant", "text": "Hello"}, {"role": "user", "text": "Too salty?"},
	}})
	if answer["text"] != "Add hot water." {
		t.Errorf("answer = %q", answer["text"])
	}
	prompt := call[map[string]string](t, k, http.MethodGet, path+"/prompt", nil)["text"]
	for _, want := range []string{"Spicy Miso Ramen", "Ramen noodles 200 g", "Step 1 is done", "Step 2 is in progress", "In the kitchen: Tofu.", "Out of stock: Miso."} {
		if !strings.Contains(k.remote.gemini.asked, want) {
			t.Errorf("Gemini was not told %q", want)
		}
		if !strings.Contains(prompt, want) {
			t.Errorf("copied prompt lacks %q", want)
		}
	}
	if !strings.Contains(k.remote.gemini.asked, "Too salty?") {
		t.Error("the question did not reach Gemini")
	}
}

func TestRecipeIsSavedWhenTheScreenDisconnects(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.remote.gemini.gate = make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.URL+"/api/recipes/generate", strings.NewReader(`{"wish":"ramen"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res, err := k.Client().Do(req); err == nil {
		_ = res.Body.Close()
		t.Fatal("the request finished before the screen disconnected")
	}
	time.Sleep(50 * time.Millisecond) // let the server notice
	close(k.remote.gemini.gate)
	eventually(t, "the recipe", func() bool {
		return len(call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil)) == 1
	})
}
