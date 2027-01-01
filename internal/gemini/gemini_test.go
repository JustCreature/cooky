package gemini_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/journal"
)

// google is a fake of the API. Each model behaves as its handler says; the others answer with their name.
type google struct {
	behave map[string]http.HandlerFunc

	mu    sync.Mutex
	asked []string
}

func (g *google) RoundTrip(r *http.Request) (*http.Response, error) {
	model, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1beta/models/"), ":")
	if strings.HasSuffix(r.URL.Path, "/decisions") {
		model = "decide"
	}
	g.mu.Lock()
	g.asked = append(g.asked, model)
	g.mu.Unlock()
	w := httptest.NewRecorder()
	if handler := g.behave[model]; handler != nil {
		handler(w, r)
	} else {
		says(model)(w, r)
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return w.Result(), nil
}

// models returns who was asked since the last call.
func (g *google) models() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	asked := strings.Join(g.asked, " ")
	g.asked = nil
	return asked
}

func says(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{
			"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": text}}},
		}}})
	}
}

func fails(status int, message, retryDelay string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":{"code":%d,"message":%q,"details":[{"retryDelay":%q}]}}`, status, message, retryDelay)
	}
}

func takes(d time.Duration, then http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(d):
			then(w, r)
		}
	}
}

// with runs a test in a bubble where time passes at once.
func with(t *testing.T, behave map[string]http.HandlerFunc, test func(*testing.T, *google, *gemini.Gemini)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		fake := &google{behave: behave}
		g, err := gemini.Connect(t.Context(), "key", "https://google.example", &http.Client{Transport: fake})
		if err != nil {
			t.Fatal(err)
		}
		test(t, fake, g)
	})
}

func task(models ...string) gemini.Task {
	return gemini.Task{Models: models, Thinking: gemini.Minimal, Patience: 8 * time.Second, Timeout: time.Minute}
}

func ask(t *testing.T, c *gemini.Client) (string, error) {
	t.Helper()
	return c.Chat(t.Context(), "Be nice", []domain.ChatMessage{{Role: domain.ChatUser, Text: "Hi"}})
}

func expect(t *testing.T, c *gemini.Client, want string) {
	t.Helper()
	if got, err := ask(t, c); err != nil || got != want {
		t.Errorf("answer = %q (%v), want %q", got, err, want)
	}
}

func TestASlowModelGetsCompanyAndTheFirstAnswerCounts(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"best": takes(30*time.Second, says("best"))}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		client, began := g.For(task("best", "good", "small")), time.Now()
		expect(t, client, "good")
		if took := time.Since(began); took != 8*time.Second {
			t.Errorf("it took %s", took)
		}
		expect(t, client, "good") // nobody waits for the best model again soon
		if got := fake.models(); got != "best good good" {
			t.Errorf("asked %s", got)
		}
		time.Sleep(11 * time.Minute)
		expect(t, client, "good")
		if got := fake.models(); got != "best good" {
			t.Errorf("later asked %s", got)
		}
		time.Sleep(11 * time.Minute) // it was too slow twice, so it rests longer
		expect(t, client, "good")
		if got := fake.models(); got != "good" {
			t.Errorf("even later asked %s", got)
		}
	})
}

func TestAfterTheFirstModelTheOthersGetHalfTheTime(t *testing.T) {
	slow := map[string]http.HandlerFunc{"best": takes(time.Minute, says("best")), "good": takes(time.Minute, says("good")), "fair": takes(3*time.Second, says("fair"))}
	with(t, slow, func(t *testing.T, _ *google, g *gemini.Gemini) {
		began := time.Now()
		expect(t, g.For(task("best", "good", "fair", "small")), "fair")
		if took := time.Since(began); took != 15*time.Second { // 8 + 4 + 3
			t.Errorf("it took %s", took)
		}
	})
}

// The others have only a few requests a day, and are overloaded more often.
func TestALiteModelAlwaysGetsAllOfTheTime(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"stuck": takes(time.Hour, nil), "new-lite": takes(7*time.Second, says("new-lite")), "rare": says("rare")}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		expect(t, g.For(task("stuck", "new-lite", "rare")), "new-lite")
		if got := fake.models(); got != "stuck new-lite" {
			t.Errorf("asked %s", got)
		}
	})
}

func TestASlowModelCanStillWin(t *testing.T) {
	slow := map[string]http.HandlerFunc{"best": takes(10*time.Second, says("best")), "good": takes(time.Minute, says("good")), "small": takes(time.Minute, says("small"))}
	with(t, slow, func(t *testing.T, fake *google, g *gemini.Gemini) {
		client := g.For(task("best", "good", "small"))
		expect(t, client, "best")
		expect(t, client, "best") // still the first one
		if got := fake.models(); got != "best good best good" {
			t.Errorf("asked %s", got)
		}
	})
}

// The exam holds questions back to keep to the limits of its key.
func TestAnAnswerCanGetMoreTime(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"best": takes(5*time.Minute, says("best"))}, func(t *testing.T, _ *google, g *gemini.Gemini) {
		if _, err := ask(t, g.For(task("best"))); !errors.Is(err, domain.ErrUnavailable) {
			t.Errorf("err = %v, although a model has only a minute", err)
		}
		g.Wait = 10 * time.Minute
		expect(t, g.For(task("best")), "best")
	})
}

func TestAModelWithoutQuotaIsLeftAloneUntilItHasSome(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"best": fails(429, "per day", "71660s")}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		expect(t, g.For(task("best", "good")), "good")
		expect(t, g.For(task("best", "good")), "good") // another client knows it, too
		if got := fake.models(); got != "best good good" {
			t.Errorf("asked %s", got)
		}
		if _, err := ask(t, g.For(task("best"))); !errors.Is(err, domain.ErrUnavailable) || !strings.Contains(err.Error(), "new ones in 20 hours") {
			t.Errorf("err = %v", err)
		}
		time.Sleep(20 * time.Hour)
		fake.behave = nil // it is a new day
		expect(t, g.For(task("best", "good")), "best")
	})
}

func TestModelsAreAskedAgainWhenTheyAreReady(t *testing.T) {
	busy := map[string]http.HandlerFunc{"best": fails(429, "per minute", "20s"), "good": fails(503, "overloaded", "")}
	with(t, busy, func(t *testing.T, fake *google, g *gemini.Gemini) {
		began := time.Now()
		if _, err := ask(t, g.For(task("best", "good"))); !errors.Is(err, domain.ErrUnavailable) {
			t.Errorf("err = %v", err)
		}
		if got := fake.models(); got != "best good good best" {
			t.Errorf("asked %s", got)
		}
		if took := time.Since(began); took != 20*time.Second {
			t.Errorf("it took %s", took)
		}
	})
}

func TestEveryModelThinksAsMuchAsItCan(t *testing.T) {
	var levels []string
	picky := func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			GenerationConfig struct {
				ThinkingConfig struct{ ThinkingLevel string }
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		level := body.GenerationConfig.ThinkingConfig.ThinkingLevel
		levels = append(levels, level)
		if level == "MINIMAL" {
			fails(400, "Thinking level MINIMAL is not supported for this model.", "")(w, r)
			return
		}
		says("best")(w, r)
	}
	with(t, map[string]http.HandlerFunc{"best": picky}, func(t *testing.T, _ *google, g *gemini.Gemini) {
		expect(t, g.For(task("best", "good")), "best")
		expect(t, g.For(task("best", "good")), "best")
		if got := strings.Join(levels, " "); got != "MINIMAL LOW LOW" {
			t.Errorf("levels = %s", got)
		}
	})
}

func TestAModelThatOnlyWritesDownSpeechIsNotAskedToThink(t *testing.T) {
	speech := func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); strings.Contains(string(body), "thinkingConfig") {
			fails(400, "Invalid argument.", "")(w, r) // it does not always say why
			return
		}
		says("two eggs")(w, r)
	}
	with(t, map[string]http.HandlerFunc{"speech": speech}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		client := g.For(gemini.Task{Models: []string{"speech"}, Patience: time.Second, Timeout: time.Minute})
		if text, err := client.Transcribe(t.Context(), gemini.Attachment{MIME: "audio/wav", Data: []byte("sound")}); err != nil || text != "two eggs" {
			t.Errorf("text = %q (%v)", text, err)
		}
		if got := fake.models(); got != "speech" {
			t.Errorf("asked %s, want one request", got)
		}
	})
}

func TestOtherModelsHelpUnlessTheyWouldFailAsWell(t *testing.T) {
	for name, c := range map[string]struct {
		best  http.HandlerFunc
		asked string
	}{
		"a video that only others understand": {fails(400, "Agentic video processing is not enabled for this model", ""), "best good"},
		"no answer":                           {says(""), "best good"},
		"a wrong key":                         {fails(400, "API key not valid. Please pass a valid API key.", ""), "best"},
		"no permission":                       {fails(403, "denied", ""), "best"},
	} {
		with(t, map[string]http.HandlerFunc{"best": c.best}, func(t *testing.T, fake *google, g *gemini.Gemini) {
			_, _ = ask(t, g.For(task("best", "good")))
			if got := fake.models(); got != c.asked {
				t.Errorf("%s: asked %s, want %s", name, got, c.asked)
			}
		})
	}
}

func TestSmallModelsChooseWhenTheDecisionModelCannot(t *testing.T) {
	broken := map[string]http.HandlerFunc{"decide": fails(429, "per minute", "50s"), "small": says(`{"a":{"option":"yes","sure":"likely"},"b":{"option":"maybe","sure":"certain"},"c":{"option":"no","sure":"certain"},"d":{"option":"no"}}`)}
	with(t, broken, func(t *testing.T, fake *google, g *gemini.Gemini) {
		judge, options := gemini.NewJudge(g.For(task("decide")), g.For(task("small"))), map[string]string{"yes": "It is", "no": "It is not"}
		picks, err := judge.Choose(t.Context(), "A lemon", map[string]gemini.Choice{
			"a": {Question: "Is it a fruit?", Options: options}, "b": {Question: "Is it sweet?", Options: options},
			"c": {Question: "Is it blue?", Options: options}, "d": {Question: "Is it organic?", Options: options},
		})
		// "maybe" was not offered. Nobody is as sure as a decision model can be, and who does not say it is not sure at all.
		want := map[string]gemini.Pick{"a": {Option: "yes", Confidence: 0.5}, "c": {Option: "no", Confidence: 0.9}, "d": {Option: "no"}}
		if err != nil || !maps.Equal(picks, want) {
			t.Errorf("picks = %v (%v), want %v", picks, err, want)
		}
		if got := fake.models(); got != "decide small" {
			t.Errorf("asked %s", got)
		}
	})
}

func TestADecisionThatWasNotOfferedIsNoAnswer(t *testing.T) {
	decides := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{
			"a": map[string]any{"type": "choice", "choice": "product9", "confidence": 0.9},
			"z": map[string]any{"type": "choice", "choice": "product0", "confidence": 0.9},
		}})
	}
	with(t, map[string]http.HandlerFunc{"decide": decides, "small": says(`{"a":{"option":"product0","sure":"certain"}}`)}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		judge := gemini.NewJudge(g.For(task("decide")), g.For(task("small")))
		picks, err := judge.Choose(t.Context(), "Milk", map[string]gemini.Choice{"a": {Question: "What is it?", Options: map[string]string{"product0": "Milk", "none": "None"}}})
		if err != nil || len(picks) != 1 || picks["a"].Option != "product0" {
			t.Errorf("picks = %v (%v)", picks, err)
		}
		if got := fake.models(); got != "decide small" {
			t.Errorf("asked %s", got)
		}
	})
}

func hurried(models ...string) gemini.Task {
	return gemini.Task{Models: models, Thinking: gemini.Minimal, Patience: 3 * time.Second, Timeout: time.Minute}
}

// Every kind of question used to find out for itself that a model is overloaded, and each time that cost one of its 20 requests.
func TestAllQuestionsKnowWhichModelIsOverloaded(t *testing.T) {
	for name, overloaded := range map[string]http.HandlerFunc{
		"refuses":   fails(503, "high demand", ""),
		"gives up":  fails(504, "deadline expired", ""),
		"is silent": takes(40*time.Second, says("best")),
	} {
		with(t, map[string]http.HandlerFunc{"best": overloaded}, func(t *testing.T, fake *google, g *gemini.Gemini) {
			expect(t, g.For(task("best", "good")), "good")
			expect(t, g.For(task("best", "good")), "good")
			expect(t, g.For(hurried("best", "good")), "good")
			if got := fake.models(); got != "best good good good" {
				t.Errorf("%s: asked %s", name, got)
			}
			fake.behave = nil
			time.Sleep(11 * time.Minute)
			expect(t, g.For(hurried("best", "good")), "best")
			expect(t, g.For(task("best", "good")), "best")
		})
	}
}

func TestOnlyPatientQuestionsAskAModelThatIsABitSlow(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"best": takes(5*time.Second, says("best"))}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		expect(t, g.For(hurried("best", "good")), "good")
		expect(t, g.For(hurried("best", "good")), "good")
		expect(t, g.For(task("best", "good")), "best")    // which waits for 8 seconds
		expect(t, g.For(hurried("best", "good")), "good") // 5 seconds are still too long for this one
		expect(t, g.For(task("best", "good")), "best")
		if got := fake.models(); got != "best good good best good best" {
			t.Errorf("asked %s", got)
		}
		fake.behave = nil // now it is fast for everybody
		expect(t, g.For(task("best", "good")), "best")
		expect(t, g.For(hurried("best", "good")), "best")
	})
}

// 3.5 Flash-Lite is often overloaded for a moment. When it rested like the others, a weaker model answered nearly everything.
func TestALiteModelIsSoonAskedAgain(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"new-lite": fails(503, "high demand", "")}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		expect(t, g.For(task("new-lite", "good")), "good")
		expect(t, g.For(task("new-lite", "good")), "good")
		time.Sleep(61 * time.Second)
		expect(t, g.For(task("new-lite", "good")), "good") // still overloaded, and now it rests for 2 minutes
		time.Sleep(61 * time.Second)
		expect(t, g.For(task("new-lite", "good")), "good")
		fake.behave = nil
		time.Sleep(time.Minute)
		expect(t, g.For(task("new-lite", "good")), "new-lite")
		if got := fake.models(); got != "new-lite good good new-lite good good new-lite" {
			t.Errorf("asked %s", got)
		}
	})
}

func TestARestGetsLongerOnlyWhenTheOverloadGoesOn(t *testing.T) {
	with(t, map[string]http.HandlerFunc{"best": fails(503, "high demand", "")}, func(t *testing.T, fake *google, g *gemini.Gemini) {
		rests := func(d time.Duration) {
			t.Helper()
			fake.models()
			expect(t, g.For(task("best", "good")), "good")
			time.Sleep(d - time.Minute)
			expect(t, g.For(task("best", "good")), "good")
			if got := fake.models(); got != "best good good" {
				t.Errorf("asked %s within %s", got, d)
			}
			time.Sleep(2 * time.Minute)
		}
		var together sync.WaitGroup
		for range 3 { // that is still the same overload
			together.Go(func() { _, _ = ask(t, g.For(task("best", "good"))) })
		}
		together.Wait()
		time.Sleep(11 * time.Minute)
		rests(20 * time.Minute)
		rests(40 * time.Minute)
		time.Sleep(8 * time.Hour) // the next morning
		rests(10 * time.Minute)
	})
}

// Every question costs a request, also when nobody waits for its answer.
func TestTheJournalHasAllQuestions(t *testing.T) {
	counted := func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"good"}]}}],"usageMetadata":{"promptTokenCount":900,"thoughtsTokenCount":40,"candidatesTokenCount":7}}`)
	}
	with(t, map[string]http.HandlerFunc{"busy": fails(503, "high demand", ""), "best": takes(40*time.Second, says("best")), "good": takes(time.Second, counted)}, func(t *testing.T, _ *google, g *gemini.Gemini) {
		book := &journal.Journal{Dir: t.TempDir(), Zone: time.UTC, Now: time.Now}
		client := task("busy", "best", "good")
		client.Name = "talking"
		if _, err := g.For(client).Chat(book.Into(t.Context()), "Be nice. Here is what they said: a secret", []domain.ChatMessage{{Role: domain.ChatUser, Text: "Hi"}}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		var out strings.Builder
		if err := book.Print(&out, "", "", ""); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"gemini task=talking purpose=Be nice model=busy (0.0 s) error=503 high demand\n",
			"gemini task=talking purpose=Be nice model=good as well (1.0 s) in=900 thoughts=40 out=7 answer=good\n",
			"gemini task=talking purpose=Be nice model=best (9.0 s) nobody waited error=",
		} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("no %q in\n%s", want, out.String())
			}
		}
	})
}
