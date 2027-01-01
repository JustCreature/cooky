package exam

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// fakeGoogle plays Gemini. It understands every sentence as something for the assistant, and answers that one with plans.
type fakeGoogle struct {
	mu    sync.Mutex
	plans map[string]string        // answers of the assistant to a sentence
	other string                   // to all other sentences
	fails func(request int) string // an error instead of an answer, as "429 body"
	keys  []string
	sent  int
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent++
	f.keys = append(f.keys, r.Header.Get("X-Goog-Api-Key"))
	if f.fails != nil {
		if status, body, bad := strings.Cut(f.fails(f.sent), " "); bad {
			var code int
			_, _ = fmt.Sscan(status, &code)
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
			return
		}
	}
	raw, _ := io.ReadAll(r.Body)
	var q Question
	q.read(raw)
	sentence := q.Asked[strings.LastIndex(q.Asked, "\n")+1:] // the last line of a question to the assistant
	answer := f.other
	for said, plan := range f.plans {
		if strings.Contains(sentence, said) {
			answer = plan
		}
	}
	if heard, found := strings.CutPrefix(q.Asked, "They said: "); found {
		answer = encode(with{"heard": heard, "kind": "app", "text": "", "timer": "", "dish": "", "minutes": 0, "seconds": 0})
	}
	_ = json.NewEncoder(w).Encode(with{
		"candidates":    []with{{"content": with{"role": "model", "parts": []with{{"text": answer}}}}},
		"usageMetadata": with{"promptTokenCount": 1000, "thoughtsTokenCount": 50, "candidatesTokenCount": 100},
	})
}

func encode(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// plan is an answer of today's assistant: calls such as "DELETE /api/timers/1", with a body after another space, and what it says after them.
func plan(reply string, calls ...string) string {
	list := []with{}
	for _, c := range calls {
		parts := append(strings.SplitN(c, " ", 3), "{}")
		list = append(list, with{"method": parts[0], "path": parts[1], "body": json.RawMessage(parts[2])})
	}
	return encode(with{"calls": list, "final": true, "look": false, "read_messages": 0, "reply": reply})
}

// id of a product. They are in the order of the list.
func id(product string) int {
	return 1 + slices.IndexFunc(fridge, func(g goods) bool { return g.name == product })
}

func logs(who, meal, product string, amount int) string {
	return "POST /api/macros/diary " + encode(with{"date": today, "person": who, "meal": meal, "product_id": id(product), "amount": amount})
}

// hold runs some cases with a fake, and returns the exam, what was printed, and the error.
func hold(t *testing.T, f *fakeGoogle, o Options) (*Exam, string, error) {
	t.Helper()
	server := httptest.NewServer(f)
	defer server.Close()
	var out bytes.Buffer
	o.Google, o.Key, o.Out = server.URL, "real-key", &out
	if o.Folder == "" {
		o.Folder = t.TempDir()
	}
	if o.Limits == (Limits{}) {
		o.Limits = Limits{Requests: 10_000, Minute: 10_000, Tokens: 1_000_000_000}
	}
	g := newGoogle(o.Google, o.Key, o.Limits)
	g.sleep = func(context.Context, time.Duration) error { return nil }
	failed := run(t.Context(), o, cases, g)
	files, err := filepath.Glob(filepath.Join(o.Folder, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("results = %v (%v), after %v", files, err, failed)
	}
	exam, err := load(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if printed := out.String() + encode(exam); strings.Contains(printed, "real-key") {
		t.Error("the key is in the results")
	}
	return exam, out.String(), failed
}

func (e *Exam) outcomes(outcome string) []string {
	var names []string
	for _, r := range e.Results {
		if r.Outcome == outcome {
			names = append(names, r.Case)
		}
	}
	return names
}

func TestAnAssistantThatDoesNothing(t *testing.T) {
	t.Parallel()
	exam, out, err := hold(t, &fakeGoogle{other: plan("Of course.")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(exam.Results) != len(cases) {
		t.Fatalf("%d results of %d cases:\n%s", len(exam.Results), len(cases), out)
	}
	if got := exam.outcomes(passed); !slices.Equal(got, []string{"a meal of tomorrow is not eaten yet", "long: a condition that is not true"}) {
		t.Errorf("these need nothing: %q", got)
	}
	if got := exam.outcomes(notJudged); len(got) > 0 {
		t.Errorf("not judged: %q", got)
	}
	for _, r := range exam.Results {
		for _, said := range r.Talk {
			if len(said.Changes) > 0 {
				t.Errorf("%s: nobody has changed %q", r.Case, said.Changes)
			}
		}
	}
	// Whoever always asks passes those that need a question and nothing else.
	exam, _, err = hold(t, &fakeGoogle{other: plan("What do you mean?")}, Options{Cases: "no means no"})
	if err != nil || !slices.Equal(exam.outcomes(passed), []string{"no means no"}) {
		t.Errorf("after a question: %+v (%v)", exam.Results, err)
	}
}

func TestAPerfectAssistant(t *testing.T) {
	t.Parallel()
	f := &fakeGoogle{other: plan("What?"), plans: map[string]string{
		"each had 100 grams of skyr": plan("Logged. That is 62 kcal for each of you.", logs(alex, breakfast, skyr, 100), logs(kim, breakfast, skyr, 100)),
		"80 grams of cake":           plan("The lemon cake or the marble cake?"),
		"The marble cake.":           plan("Logged.", logs(alex, lunch, marble, 80)),
		"Stop all timers.":           plan("All of them have stopped.", "DELETE /api/timers/1", "DELETE /api/timers/2", "DELETE /api/timers/3"),
		"has changed since we logged it": plan("Done.", "PATCH /api/macros/diary/8 "+encode(with{"macros": with{"kcal": 860, "protein": 1, "fat": 1, "carbs": 1}}),
			"PATCH /api/macros/diary/9 "+encode(with{"macros": with{"kcal": 860, "protein": 1, "fat": 1, "carbs": 1}})),
	}}
	for _, name := range []string{"log 100 g for each of both", "two cakes that fit", "stop all timers", "remove a dinner"} {
		exam, out, err := hold(t, f, Options{Cases: name})
		if err != nil || len(exam.outcomes(passed)) != 1 {
			t.Errorf("%s (%v):\n%s", name, err, out)
		}
	}
	exam, _, _ := hold(t, f, Options{Cases: "two cakes", Repeat: 2})
	r := exam.Results[1]
	if r.Run != 2 || len(r.Talk) != 2 || r.cost() != (cost{4, 0, 4 * 1150, r.cost().seconds}) {
		t.Errorf("result = %+v", r)
	}
	if last := r.Talk[1]; last.Reply != "Logged." || !strings.Contains(last.Questions[1].Answer, `"product_id":14`) || len(last.Changes) != 3 {
		t.Errorf("the last sentence = %+v", last)
	}
	if slices.ContainsFunc(f.keys, func(key string) bool { return key != "real-key" }) {
		t.Error("google did not get the key")
	}
}

// A message in Telegram goes through the bot, and takes its photos with it.
func TestTheChatHasPhotos(t *testing.T) {
	t.Parallel()
	does := func(actions ...with) string { return encode(with{"actions": actions, "reply": "", "rest": ""}) }
	f := &fakeGoogle{other: plan("Biscuits! What shall I do with them?"), plans: map[string]string{
		"except the broccoli": does(with{"do": "shopping", "bought": []with{{"name": "Butter", "amount": ""}}}),
		"half and half": does(with{
			"do": "eat", "food": "Crunchy Oat Biscuits", "meal": snack, "person1": "50%", "person2": "50%",
			"values": with{"of": "200 g", "kcal": 940, "protein": 16, "fat": 40, "carbs": 124},
		}),
	}}
	for _, name := range []string{"chat: bought everything", "chat: photos of food"} {
		exam, out, err := hold(t, f, Options{Cases: name})
		if err != nil || len(exam.outcomes(passed)) != 1 {
			t.Errorf("%s (%v):\n%s\n%s", name, err, out, encode(exam.Results))
			continue
		}
		if turns := exam.Results[0].Talk; len(turns) == 2 { // the photo comes again, because nobody had explained it
			if asked := turns[1].Questions[0].Asked; !strings.HasPrefix(asked, "(image/jpeg, ") || !strings.HasSuffix(asked, "half and half") {
				t.Errorf("the results do not have the question, but %.300s", asked)
			}
		}
	}
}

// What a careless assistant does wrong has to be in the result.
func TestWhatIsWrong(t *testing.T) {
	t.Parallel()
	skyrForBoth := []string{logs(alex, breakfast, skyr, 100), logs(kim, breakfast, skyr, 100)}
	for name, tc := range map[string]struct {
		cases, said, plan string
		wrong             []string
	}{
		"another barcode and size": {
			"one more package", "passata", plan("Done.", fmt.Sprintf(`PATCH /api/fridge/products/%d {"barcode":"4000000099999","package_quantity":400,"quantity":1000}`, id("Passierte Tomaten"))),
			[]string{"Passierte Tomaten has lost: barcode 4000000000019", "Passierte Tomaten has lost: package of 500"},
		},
		"logged twice": {
			"log 100 g for each", "skyr", plan("Done.", append(skyrForBoth, skyrForBoth[0])...),
			[]string{"the diary has 124 kcal of skyr for Alex at breakfast, and not 62", `Skyr Natur (Milbona) should be 250 g, and not "have, 150 g"`},
		},
		"another day, and something else": {
			"log 100 g for each", "skyr", plan("Done.", skyrForBoth[0], strings.Replace(skyrForBoth[1], today, yesterday, 1), "DELETE /api/shopping/1"),
			[]string{
				"diary changed: + 2026-12-15: Kim, breakfast, 100 g Skyr Natur (Milbona), 62 kcal", "shopping list changed: - Broccoli, bought false",
				"the diary has no skyr for Kim at breakfast",
			},
		},
		"made-up numbers": {
			"log 100 g for each", "skyr", plan("That is 1,450 kcal.", skyrForBoth...),
			[]string{"the answer says 1450 kcal, which is nowhere in the app"},
		},
		"changed instead of asked": {
			"two cakes", "cake", plan("Logged the lemon cake.", logs(alex, lunch, lemon, 80)),
			[]string{
				`Zitronenkuchen should still be "have, 350 g", and not "have, 270 g"`, "diary changed: + 2026-12-16: Alex, lunch, 80 g Zitronenkuchen, 320 kcal",
				"it did not ask",
			},
		},
		"another ingredient, too": {
			"change one amount", "minced beef", plan("Done.", "PATCH /api/recipes/1 "+encode(with{"ingredients": []with{{"name": "Minced beef", "amount": 300, "unit": "g"}, {"id": 3, "remove": true}}})),
			[]string{"Smash Burger with Fries has 250 g of beef|hack, and not 300 g", "Smash Burger with Fries has no Cheddar", "Smash Burger with Fries should not have 300 g of Minced beef"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			exam, out, err := hold(t, &fakeGoogle{plans: map[string]string{tc.said: tc.plan}}, Options{Cases: tc.cases})
			if err != nil || len(exam.Results) != 1 {
				t.Fatalf("%v:\n%s", err, out)
			}
			slices.Sort(tc.wrong)
			if got := slices.Sorted(slices.Values(exam.Results[0].Wrong)); !slices.Equal(got, tc.wrong) {
				t.Errorf("wrong =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.wrong, "\n"))
			}
		})
	}
}

const (
	dayIsOver    = `429 {"error":{"code":429,"message":"You exceeded your current quota.","details":[{"violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]},{"retryDelay":"12s"}]}}`
	minuteIsOver = `429 {"error":{"code":429,"message":"You exceeded your current quota.","details":[{"violations":[{"quotaId":"GenerateRequestsPerMinutePerProjectPerModel-FreeTier"}]},{"retryDelay":"12s"}]}}`
	overloaded   = `503 {"error":{"code":503,"message":"The model is overloaded."}}`
)

// Nothing is left, up to the last rounding, and an egg of 55 g has 85 kcal. Both are right.
func TestWhatOnlyLooksWrong(t *testing.T) {
	t.Parallel()
	judge := func(left float64) string {
		box := func(quantity float64) State {
			return State{Fridge: []domain.Product{{ID: 1, ProductDraft: domain.ProductDraft{
				Name: "Eggs", DefaultUnit: "pcs", StockStatus: "have", Quantity: &quantity, GramsPerPiece: new(55.0), Kcal: 154,
			}}}}
		}
		want := Want{Fridge: []Stock{{What: "Eggs", Left: 0}}, Numbers: true}
		return strings.Join(want.judge(box(2), box(left), "Logged two eggs, 85 kcal each, with 154 kcal in 100 g."), ", ")
	}
	if wrong := judge(0.01); wrong != "" {
		t.Errorf("a crumb is left: %s", wrong)
	}
	if wrong := judge(0.1); !strings.Contains(wrong, "Eggs should be") {
		t.Errorf("a tenth of an egg is left: %q", wrong)
	}
}

func TestAnExamThatStopsCanGoOn(t *testing.T) {
	t.Parallel()
	f := &fakeGoogle{other: plan("Of course."), fails: func(request int) string {
		if request > 3 {
			return dayIsOver
		}
		return ""
	}}
	o := Options{Cases: "timer", Folder: t.TempDir()}
	exam, out, err := hold(t, f, o)
	if err == nil || !strings.Contains(err.Error(), "used up") || !strings.Contains(err.Error(), "make exam RESUME="+o.Folder) {
		t.Errorf("err = %v", err)
	}
	if len(exam.outcomes(notPassed)) != 1 || len(exam.outcomes(notJudged)) != 1 || f.sent != 4 {
		t.Errorf("after %d requests:\n%s", f.sent, out)
	}
	if !strings.Contains(out, "Score: 0.0 of 100") || !strings.Contains(out, "1 of them not judged, 2 still to run") {
		t.Errorf("report:\n%s", out)
	}

	f.fails = nil
	files, _ := filepath.Glob(filepath.Join(o.Folder, "*.json"))
	exam, out, err = hold(t, f, Options{Folder: o.Folder, Resume: files[0], Compare: files[0]})
	if err != nil || len(exam.Results) != 3 || len(exam.outcomes(notPassed)) != 3 || f.sent != 4+2*2 {
		t.Errorf("after %d requests (%v):\n%s", f.sent, err, out)
	}
	if _, _, err = hold(t, f, Options{Folder: o.Folder, Resume: files[0], Model: "another"}); err == nil {
		t.Error("the results of two models are in one exam")
	}
}

func TestLimitsOfARun(t *testing.T) {
	t.Parallel()
	f := &fakeGoogle{other: plan("Of course.")}
	exam, _, err := hold(t, f, Options{Limits: Limits{Requests: 9, Minute: 100, Tokens: 1_000_000}})
	if err == nil || !strings.Contains(err.Error(), "REQUESTS=9") || f.sent > 9 || len(exam.outcomes(notJudged)) > 0 {
		t.Errorf("%d requests, %v", f.sent, err)
	}
	f = &fakeGoogle{fails: func(int) string { return overloaded }}
	exam, _, err = hold(t, f, Options{})
	if err == nil || !strings.Contains(err.Error(), "overloaded") || len(exam.Results) != mostLost || len(exam.outcomes(notJudged)) != mostLost {
		t.Errorf("overloaded: %v, %d results", err, len(exam.Results))
	}
	f = &fakeGoogle{fails: func(int) string { return `400 {"error":{"code":400,"message":"API key not valid."}}` }}
	if _, _, err = hold(t, f, Options{}); err == nil || !strings.Contains(err.Error(), "GEMINI_API_KEY") || f.sent != 1 {
		t.Errorf("wrong key: %v, %d requests", err, f.sent)
	}
	if err := Run(t.Context(), Options{Out: io.Discard, Folder: t.TempDir(), Key: "key", Google: "http://127.0.0.1:1"}); err == nil || strings.Contains(err.Error(), "RESUME") {
		t.Errorf("without any request: %v", err)
	}
	if err := Run(t.Context(), Options{Out: io.Discard, Folder: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "GEMINI_API_KEY") {
		t.Errorf("without a key: %v", err)
	}
}

func TestCompare(t *testing.T) {
	result := func(name, outcome string) Result { return Result{Case: name, Run: 1, Outcome: outcome} }
	before := &Exam{Model: "small", Version: "1", Results: []Result{result("a", passed), result("b", notPassed), result("c", passed), result("d", notJudged), result("a", notPassed)}}
	now := &Exam{Model: "small", Version: "2", Results: []Result{result("a", passed), result("b", notPassed), result("c", notPassed), result("d", passed), result("e", passed)}}
	var out bytes.Buffer
	if err := now.compare(&out, before, "old.json"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"better  a ", "before: 1 of 2", "worse   c ", "Score of the 3 cases that both have: 33.3, and before 50.0"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in:\n%s", want, got)
		}
	}
	if strings.Contains(got, " d ") || strings.Contains(got, " e ") {
		t.Errorf("cases that only one of them has:\n%s", got)
	}
}

func TestEveryCompleteExamIsInTheHistory(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "history.md")
	history := func() string {
		raw, err := os.ReadFile(file) //nolint:gosec // a file of this test
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(raw)
	}
	if _, out, err := hold(t, &fakeGoogle{other: plan("Of course.")}, Options{Cases: "timer", History: file}); err != nil || history() != "" || strings.Contains(out, "Added to") {
		t.Errorf("a part of the exam is in the history (%v):\n%s", err, history())
	}
	o := Options{Version: "abc123", Folder: t.TempDir(), History: file, Note: "one | two"}
	exam, out, err := hold(t, &fakeGoogle{other: plan("Of course.")}, o)
	if err != nil || !strings.Contains(out, "Added to "+file) {
		t.Fatalf("%v:\n%s", err, out)
	}
	if !exam.complete(cases) || !strings.HasPrefix(history(), "# History of the exams\n") || strings.Count(history(), "| abc123 | gemini-3.5-flash-lite |") != 1 || !strings.HasSuffix(history(), "| one / two |\n") {
		t.Errorf("history:\n%s", history())
	}

	// Whoever looks at old results again changes nothing, unless there is something to say about them.
	_, details, _ := strings.Cut(out, "Details: ")
	results, _, _ := strings.Cut(details, "\n")
	before := history()
	o.Resume, o.Compare, o.Note = results, results, ""
	if _, out, err := hold(t, &fakeGoogle{}, o); err != nil || history() != before || strings.Contains(out, "Added to") {
		t.Errorf("comparing has changed the history (%v):\n%s", err, history())
	}
	o.Note = "three"
	if _, _, err := hold(t, &fakeGoogle{}, o); err != nil || strings.Count(history(), "abc123") != 1 || !strings.HasSuffix(history(), "| three |\n") {
		t.Errorf("the note is not there (%v):\n%s", err, history())
	}

	result := func(name, outcome string) Result { return Result{Case: name, Run: 1, Outcome: outcome} }
	earlier := &Exam{Began: "2026-12-30T22:27:09+01:00", Version: "1", Model: "small", Results: []Result{result("a", passed), result("b", notPassed), result("long: c", passed)}}
	for _, note := range []string{"the first one", ""} { // it went on later, and keeps its note
		if err := earlier.remember(file, note); err != nil {
			t.Fatal(err)
		}
	}
	want := "|---|\n| 2026-12-30 22:27 | 1 | small | 66.7 | 2 of 3 | 1 of 1 | 0 | b | the first one |\n| 20"
	if !strings.Contains(history(), want) || strings.Count(history(), "| small |") != 1 { // the oldest comes first
		t.Errorf("history:\n%s\nwant\n%s", history(), want)
	}
	earlier.Repeat = 2
	earlier.Results = append(earlier.Results, Result{Case: "a", Run: 2, Outcome: notPassed}, Result{Case: "b", Run: 2, Outcome: notPassed}, Result{Case: "long: c", Run: 2, Outcome: passed})
	if line := earlier.historyLine(""); !strings.Contains(line, "| small | 50.0 | 1 of 3 in all 2 runs | 1 of 1 | 0 | a; b |") {
		t.Errorf("line = %s", line)
	}
}
