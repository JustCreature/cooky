package exam

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// question sends one to the proxy, as the app does, and returns the status.
func question(t *testing.T, g *google, size int) int {
	t.Helper()
	w := httptest.NewRecorder()
	body := strings.NewReader(`{"contents":[{"parts":[{"text":"` + strings.Repeat("a", size) + `"}]}]}`)
	g.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1beta/models/small:generateContent", body))
	return w.Code
}

// proxy returns one in front of a fake. The fake is called without a network, so that time can pass at once.
func proxy(f *fakeGoogle, limits Limits) *google {
	g := newGoogle("https://google.example", "key", limits)
	g.model = "small"
	g.client.Transport = handlerTransport{f}
	return g
}

type handlerTransport struct{ http.Handler }

func (h handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestTheMinuteHasALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeGoogle{}
		g, began := proxy(f, Limits{Requests: 100, Minute: 2, Tokens: 1_000_000}), time.Now()
		for range 5 {
			question(t, g, 10)
		}
		if took := time.Since(began); took != 2*window { // two in each minute
			t.Errorf("five questions took %s", took)
		}
		asked, failed := g.take()
		if failed != nil || len(asked) != 5 || asked[2].Waited != window.Seconds() || asked[2].Seconds != 0 || asked[2].Errors != 0 {
			t.Errorf("asked = %+v (%v)", asked, failed)
		}
	})
	synctest.Test(t, func(t *testing.T) { // the fake counts 1000 tokens for each question, whatever its size
		g, began := proxy(&fakeGoogle{}, Limits{Requests: 100, Minute: 100, Tokens: 2500}), time.Now()
		question(t, g, 10)
		question(t, g, 10)
		if took := time.Since(began); took != 0 {
			t.Errorf("two small questions took %s", took)
		}
		question(t, g, 30_000) // larger than the limit, so it goes alone
		if took := time.Since(began); took != window {
			t.Errorf("a large question took %s", took)
		}
		if err := g.room(t.Context(), 4, 90_000); err != nil || time.Since(began) != 2*window {
			t.Errorf("room for a sentence after %s (%v)", time.Since(began), err)
		}
	})
}

func TestTheAppNeverSeesALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeGoogle{fails: func(request int) string {
			return map[int]string{1: minuteIsOver, 2: overloaded}[request]
		}}
		g, began := proxy(f, Limits{Requests: 100, Minute: 100, Tokens: 1_000_000}), time.Now()
		if status := question(t, g, 10); status != http.StatusOK {
			t.Errorf("status = %d", status)
		}
		if took := time.Since(began); took != 13*time.Second+40*time.Second { // what Google says, and then the pause of the second try
			t.Errorf("it took %s", took)
		}
		if asked, failed := g.take(); failed != nil || len(asked) != 1 || asked[0].Requests != 3 || asked[0].Errors != 2 || asked[0].In != 1000 {
			t.Errorf("asked = %+v (%v)", asked, failed)
		}

		f.fails = func(int) string { return overloaded }
		if status := question(t, g, 10); status != http.StatusForbidden {
			t.Errorf("status = %d", status)
		}
		if _, failed := g.take(); failed == nil || g.ended() != nil {
			t.Errorf("an overloaded model ends the case and not the run: %v, %v", failed, g.ended())
		}
		f.fails = func(int) string { return dayIsOver }
		sent := f.sent
		question(t, g, 10)
		question(t, g, 10) // nobody asks Google any more
		if g.ended() == nil || f.sent != sent+1 {
			t.Errorf("after the last request of the day: %v, %d requests", g.ended(), f.sent-sent)
		}
	})
}

func TestTheAppCanGiveUp(t *testing.T) {
	g := proxy(&fakeGoogle{}, Limits{Requests: 100, Minute: 100, Tokens: 1_000_000})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	g.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1beta/models/small:generateContent", strings.NewReader("{}")))
	if _, failed := g.take(); failed != nil {
		t.Errorf("a question that the app did not want to wait for: %v", failed)
	}
	g.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1beta/models/large:generateContent", strings.NewReader("{}")))
	if err := g.ended(); err == nil || !strings.Contains(err.Error(), "only about small") {
		t.Errorf("another model: %v", err)
	}
}

func TestNumbers(t *testing.T) {
	got := numbers("That is 1,560 kcal, or 1.560 Kalorien, 62.5 calories each, and 120,5 kcal from 200 g.", true)
	if want := []float64{1560, 1560, 62.5, 120.5}; !equal(got, want) {
		t.Errorf("calories = %v, want %v", got, want)
	}
	if got := numbers("20 g for 2", false); !equal(got, []float64{20, 2}) {
		t.Errorf("numbers = %v", got)
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
