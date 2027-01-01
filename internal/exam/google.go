package exam

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	window        = 61 * time.Second // the limits of a key are for a minute, and the clock of Google is not ours
	answerTime    = 90 * time.Second // after that, a model counts as overloaded
	mostTries     = 5                // for one question
	longestAnswer = 20_000           // characters that the results keep of a question or an answer
)

// Limits of a key.
type Limits struct {
	Requests int // for the whole run
	Minute   int // requests in a minute
	Tokens   int // of the questions in a minute
}

// Question is what the app has asked Gemini, and what it got.
type Question struct {
	Rules    string  `json:"rules"`  // how they begin: they say who is asking
	Asked    string  `json:"asked"`  // the last message, which has the results of the calls before
	Answer   string  `json:"answer"` // with the calls
	Status   int     `json:"status"`
	Requests int     `json:"requests"`
	Errors   int     `json:"errors,omitempty"`
	In       int     `json:"tokens_in"`
	Cached   int     `json:"tokens_cached,omitempty"`
	Thoughts int     `json:"tokens_thoughts,omitempty"`
	Out      int     `json:"tokens_out"`
	Seconds  float64 `json:"seconds"`          // that the model needed
	Waited   float64 `json:"waited,omitempty"` // for the limits, which is no fault of the model
}

// google is what the app takes for Gemini. It passes the questions on to the real one, counts them, and keeps to the limits of the key. The app never
// sees that a limit was reached, or that a model was overloaded, because that says nothing about the assistant.
type google struct {
	address, key, model string
	limits              Limits
	now                 func() time.Time
	sleep               func(context.Context, time.Duration) error
	client              http.Client

	mu     sync.Mutex
	recent []*use // requests of the last minute, the oldest first
	sent   int    // in this run
	asked  []Question
	over   error // why the run is over
	failed error // why nobody can judge the case that runs now
}

type use struct {
	at     time.Time
	tokens int
}

func newGoogle(address, key string, limits Limits) *google {
	return &google{address: address, key: key, limits: limits, now: time.Now, sleep: pause, client: http.Client{Timeout: answerTime}}
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// take returns the questions since the last time, and why they do not count, if that is so.
func (g *google) take() (asked []Question, failed error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	asked, failed = g.asked, cmp.Or(g.over, g.failed)
	g.asked, g.failed = nil, nil
	return asked, failed
}

// ended says why the run is over, or nil.
func (g *google) ended() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.over
}

// left returns how many requests this run may still use.
func (g *google) left() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.limits.Requests - g.sent
}

// room waits until the minute has room for a whole sentence, so that the app seldom has to wait in the middle of one: some of its questions
// have a time limit of their own.
func (g *google) room(ctx context.Context, requests, tokens int) error {
	for {
		g.mu.Lock()
		wait := g.full(min(requests, g.limits.Minute), min(tokens, g.limits.Tokens))
		g.mu.Unlock()
		if wait <= 0 {
			return ctx.Err()
		}
		if err := g.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// full returns how long the last minute has no room for more requests and tokens. A question that is larger than the limit has to go alone.
func (g *google) full(requests, tokens int) time.Duration {
	now := g.now()
	g.recent = slices.DeleteFunc(g.recent, func(u *use) bool { return now.Sub(u.at) >= window })
	for _, u := range g.recent {
		tokens += u.tokens
	}
	wait := time.Duration(0)
	for i, u := range g.recent {
		if len(g.recent)-i+requests <= g.limits.Minute && tokens <= g.limits.Tokens {
			break
		}
		wait, tokens = window-now.Sub(u.at), tokens-u.tokens
	}
	return wait
}

// begin waits until one more request is allowed, and counts it.
func (g *google) begin(ctx context.Context, tokens int, q *Question) (*use, error) {
	for {
		g.mu.Lock()
		if g.over == nil && g.sent >= g.limits.Requests {
			g.over = fmt.Errorf("this run may only use %d requests (REQUESTS=)", g.limits.Requests)
		}
		if g.over != nil {
			defer g.mu.Unlock()
			return nil, g.over
		}
		wait := g.full(1, tokens)
		if wait <= 0 {
			u := &use{g.now(), tokens}
			g.recent, g.sent = append(g.recent, u), g.sent+1
			g.mu.Unlock()
			q.Requests++
			return u, nil
		}
		g.mu.Unlock()
		if err := g.wait(ctx, wait, q); err != nil {
			return nil, err
		}
	}
}

func (g *google) wait(ctx context.Context, d time.Duration, q *Question) error {
	q.Waited += d.Seconds()
	return g.sleep(ctx, d)
}

// ServeHTTP answers a question of the app.
func (g *google) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	var q Question
	q.read(body)
	answer, err := g.ask(r.Context(), r.URL.Path, body, &q)
	g.mu.Lock()
	if q.Requests > 0 {
		g.asked = append(g.asked, q)
	}
	// The app gives up some questions by itself, when a model is slow. That is part of what the exam is about, unless the limits were the reason.
	if err != nil && (r.Context().Err() == nil || q.Waited > 0) {
		g.failed = cmp.Or(g.failed, err)
	}
	g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusForbidden) // for this, the app does not try again
		answer = []byte(`{"error":{"code":403,"message":"the exam has stopped"}}`)
	} else {
		w.WriteHeader(q.Status)
	}
	_, _ = w.Write(answer) //nolint:gosec // JSON for the app
}

// ask sends a question as often as necessary. An error means that nobody can judge the case.
func (g *google) ask(ctx context.Context, path string, body []byte, q *Question) ([]byte, error) {
	if !strings.Contains(path, "/models/"+g.model+":") {
		return nil, g.end(fmt.Errorf("the app has asked %s, but the exam is only about %s", path, g.model))
	}
	for try := 1; ; try++ {
		counted, err := g.begin(ctx, len(body)/3, q) // a careful guess, until the answer says it
		if err != nil {
			return nil, err
		}
		status, answer, err := g.send(ctx, path, body, q)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		q.Status = status
		if err == nil && status == http.StatusOK {
			q.count(answer)
			g.mu.Lock()
			counted.tokens = cmp.Or(q.In, counted.tokens)
			g.mu.Unlock()
			return answer, nil
		}
		q.Errors++
		why := refusal(answer)
		var again time.Duration
		switch {
		case err != nil:
			again, err = 10*time.Second, errors.New("nobody can reach Google") // the reason would have the address in it
		case status == http.StatusTooManyRequests && why.day:
			return nil, g.end(fmt.Errorf("the requests of today for %s are used up. There are new ones at 9:00 in Germany", g.model))
		case status == http.StatusTooManyRequests:
			again, err = cmp.Or(why.delay, 30*time.Second)+time.Second, fmt.Errorf("the limit of a minute does not end: %s", why.message)
		case status >= 500:
			again, err = time.Duration(try*try)*10*time.Second, fmt.Errorf("%s is overloaded", g.model)
		case status == http.StatusUnauthorized, status == http.StatusForbidden, strings.Contains(why.message, "API key"):
			return nil, g.end(errors.New("google refuses the key in GEMINI_API_KEY"))
		case status == http.StatusNotFound:
			return nil, g.end(fmt.Errorf("google does not know the model %s", g.model))
		default: // such as a way to think that the model does not have. The app deals with it
			return answer, nil
		}
		if try == mostTries {
			if status >= 500 { // the next case can have more luck
				return nil, err
			}
			return nil, g.end(err)
		}
		if err := g.wait(ctx, again, q); err != nil {
			return nil, err
		}
	}
}

func (g *google) end(why error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.over = cmp.Or(g.over, why)
	return why
}

func (g *google) send(ctx context.Context, path string, body []byte, q *Question) (status int, answer []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.address+path, bytes.NewReader(body)) //nolint:gosec // the address is fixed
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", g.key) // only here, so that nothing else can write it down
	began := g.now()
	defer func() { q.Seconds += g.now().Sub(began).Seconds() }()
	res, err := g.client.Do(req) //nolint:gosec // the same
	if late, ok := errors.AsType[net.Error](err); ok && late.Timeout() {
		return http.StatusGatewayTimeout, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	answer, err = io.ReadAll(res.Body)
	return res.StatusCode, answer, err
}

type content struct {
	Parts []json.RawMessage `json:"parts"`
}

// text returns what somebody has said, and calls of functions as JSON. Of a photo it has only the size, or nothing else would fit into the results.
func (c content) text() string {
	var all []string
	for _, raw := range c.Parts {
		var part struct {
			Text    string `json:"text"`
			Thought bool   `json:"thought"`
			File    *struct {
				MIME string `json:"mimeType"`
				Data []byte `json:"data"`
			} `json:"inlineData"`
		}
		switch _ = json.Unmarshal(raw, &part); {
		case part.Thought:
		case part.Text != "":
			all = append(all, part.Text)
		case part.File != nil:
			all = append(all, fmt.Sprintf("(%s, %d KB)", part.File.MIME, len(part.File.Data)/1024))
		default:
			all = append(all, string(raw))
		}
	}
	return cut(strings.Join(all, "\n"))
}

func cut(text string) string {
	if letters := []rune(text); len(letters) > longestAnswer {
		return string(letters[:longestAnswer]) + " (cut off)"
	}
	return text
}

func (q *Question) read(body []byte) {
	var asked struct {
		Rules    content   `json:"systemInstruction"`
		Messages []content `json:"contents"`
	}
	_ = json.Unmarshal(body, &asked)
	q.Rules, _, _ = strings.Cut(asked.Rules.text(), "\n")
	if n := len(asked.Messages); n > 0 {
		q.Asked = asked.Messages[n-1].text()
	}
}

func (q *Question) count(answer []byte) {
	var got struct {
		Candidates []struct {
			Content content `json:"content"`
		} `json:"candidates"`
		Used struct {
			In       int `json:"promptTokenCount"`
			Cached   int `json:"cachedContentTokenCount"`
			Thoughts int `json:"thoughtsTokenCount"`
			Out      int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	_ = json.Unmarshal(answer, &got)
	if len(got.Candidates) > 0 {
		q.Answer = got.Candidates[0].Content.text()
	}
	q.In, q.Cached, q.Thoughts, q.Out = got.Used.In, got.Used.Cached, got.Used.Thoughts, got.Used.Out
}

type refused struct {
	message string
	day     bool // nothing helps before tomorrow
	delay   time.Duration
}

// refusal reads an error of Google. It names the limit that was reached, such as "GenerateRequestsPerDayPerProjectPerModel-FreeTier".
func refusal(answer []byte) refused {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Details []struct {
				Delay      string `json:"retryDelay"`
				Violations []struct {
					Limit string `json:"quotaId"`
				} `json:"violations"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(answer, &body)
	message, _, _ := strings.Cut(body.Error.Message, "\n")
	why := refused{message: message}
	for _, detail := range body.Error.Details {
		if delay, err := time.ParseDuration(detail.Delay); err == nil {
			why.delay = delay
		}
		for _, v := range detail.Violations {
			why.day = why.day || strings.Contains(v.Limit, "PerDay")
		}
	}
	why.day = why.day || why.delay > 10*time.Minute
	return why
}
