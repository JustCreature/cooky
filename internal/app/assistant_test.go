package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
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
	broken map[string]int // model name to HTTP status
	asked  string
	all    []string // every question
	models []string
	reply  func(question string) string // decides first; an empty answer leaves it to the rest
	script map[string]string            // answers for requests that contain a text, before the general answer
	picks  [][2]string                  // for questions with fixed answers: a part of the question, and one of the answer
	words  string                       // on every recording
	gate   chan struct{}                // when set, answers wait until it is closed
	gated  string                       // only answers to questions that contain this
	doubt  string                       // nobody is sure about questions that contain this
	likely string                       // the same, but one answer is more likely
	foods  map[string][7]float64        // what 100 g have that are in no fridge: kcal, protein, fat, carbs, fiber, and the grams of a piece and of a package

	waiting atomic.Int32 // requests at the gate
}

func (g *geminiFake) set(answer string, broken map[string]int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answer, g.broken, g.models, g.script, g.picks = answer, broken, nil, nil, nil
}

// down means that no model answers.
func down(status int) map[string]int {
	return map[string]int{"first": status, "second": status, "spoken": status, "fast": status, "decide": status, "speech": status}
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

// pick decides questions that contain a text: the answer is the option that contains the other one.
func (g *geminiFake) pick(question, option string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.picks = append(g.picks, [2]string{question, option})
}

// decide answers questions with fixed answers. Without a pick, nothing fits.
func (g *geminiFake) decide(body []byte) map[string]any {
	var asked struct {
		Questions map[string]struct {
			Instructions string
			Criteria     map[string]string
		}
	}
	_ = json.Unmarshal(body, &asked)
	answers := map[string]any{}
	for id, q := range asked.Questions {
		choice := "none"
		for _, pick := range g.picks {
			for option, meaning := range q.Criteria {
				if strings.Contains(q.Instructions, pick[0]) && strings.Contains(meaning, pick[1]) {
					choice = option
				}
			}
		}
		sure := 0.9
		if g.doubt != "" && strings.Contains(q.Instructions, g.doubt) {
			sure = 0.5
		}
		if g.likely != "" && strings.Contains(q.Instructions, g.likely) {
			sure = 0.66
		}
		answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": sure, "probabilities": map[string]any{choice: sure}}
	}
	return map[string]any{"answers": answers}
}

// eats makes Gemini know some food: its kcal, and then the other values.
func (g *geminiFake) eats(name string, values ...float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.foods == nil {
		g.foods = map[string][7]float64{}
	}
	var all [7]float64
	copy(all[:], values)
	g.foods[name] = all
}

// estimate answers only about the food that a test has named.
func (g *geminiFake) estimate(body []byte) string {
	foods := []map[string]any{}
	for name, values := range g.foods {
		before, _, found := strings.Cut(string(body), `,\"name\":\"`+name+`\"}`)
		if !found {
			continue
		}
		number, _ := strconv.Atoi(before[strings.LastIndex(before, ":")+1:])
		foods = append(foods, map[string]any{
			"number": number, "kcal_100g": values[0], "protein_100g": values[1], "fat_100g": values[2], "carbs_100g": values[3], "fiber_100g": values[4],
			"piece_grams": values[5], "package_grams": values[6], "confidence": 80,
		})
	}
	text, _ := json.Marshal(map[string]any{"foods": foods})
	raw, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": string(text)}}}}}})
	return string(raw)
}

// unplanned ends operate.
func (g *geminiFake) unplanned() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reply = nil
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
	body, _ := io.ReadAll(r.Body)
	if g.gate != nil && strings.Contains(string(body), g.gated) {
		g.waiting.Add(1)
		<-g.gate
		g.waiting.Add(-1)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	model, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1beta/models/"), ":")
	if strings.HasSuffix(r.URL.Path, "/decisions") {
		model = "decide"
	}
	if g.all = append(g.all, string(body)); strings.Contains(string(body), "piece_grams") && g.broken[model] == 0 { // the app asks that by itself
		_, _ = io.WriteString(w, g.estimate(body))
		return
	}
	g.models = append(g.models, model)
	g.asked = string(body)
	w.Header().Set("Content-Type", "application/json")
	if status := g.broken[model]; status != 0 {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":{"code":%d,"message":"no"}}`, status)
		return
	}
	if model == "decide" {
		_ = json.NewEncoder(w).Encode(g.decide(body))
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
	if model == "speech" {
		answer = g.words // nothing is no answer, so that the fast model gets the recording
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

func TestGeneratedRecipeLeavesTheShoppingListAlone(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", wish)
	if recipe.Title != "Spicy Miso Ramen" || len(recipe.Steps) != 3 || recipe.Steps[2].StepNum != 3 || recipe.IsPlanned {
		t.Errorf("recipe = %+v", recipe)
	}
	if list := k.shopping(t); len(list) != 0 {
		t.Errorf("shopping list = %+v, but nobody has planned to cook it", list)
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
