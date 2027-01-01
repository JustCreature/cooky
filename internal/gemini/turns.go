package gemini

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/genai"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	longestWait = 25 * time.Second // how long it is better to wait for a model than to give up
	shortRest   = 10 * time.Minute // how long a slow model is asked last. It doubles every time, because overload can last for hours
	longestRest = 2 * time.Hour
	// A free key has 500 requests a day for a Lite model, and only 20 for the others, so trying it again costs little. With the same rest for all, 3.5 Flash-Lite
	// was asked last most of the time, because it is overloaded for a moment once in 14 questions, and the weaker 3.1 answered three times as often.
	shortLite, longestLite = time.Minute, 10 * time.Minute
	forever                = time.Duration(math.MaxInt64) // how long nobody would like to wait for a model that is overloaded
)

// turn is a model that will be asked when it is ready.
type turn struct {
	model string
	ready time.Time
}

// rest is how long a slow model is asked last. All kinds of questions know about it: every request counts for the quota, also one that is
// refused or that nobody waits for any longer.
type rest struct {
	until  time.Time
	takes  time.Duration
	waited time.Duration // without an answer. Whoever has more patience than that can still ask it first
}

// first asks the models in their order and returns the first answer. A model that needs longer than the patience is not given
// up: the next one is asked as well. So nobody waits for an overloaded model, and a request that counts already can still win.
func first[T any](ctx context.Context, c *Client, purpose string, ask func(ctx context.Context, model string, used *tokens) (T, error)) (T, error) {
	var none T
	if c.shared.api == nil {
		return none, fmt.Errorf("%w: GEMINI_API_KEY is not set", domain.ErrUnavailable)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // ends the questions that nobody needs any more

	type answer struct {
		model string
		value T
		err   error
	}
	turns := c.turns()
	if len(turns) == 0 {
		return none, c.shared.usedUp(c.task.Models)
	}
	answers := make(chan answer, 2*len(turns)) // nobody reads the late ones
	asked, running := map[string]int{}, []string{}
	since := map[string]time.Time{} // when a model was asked
	late, next := false, true
	for {
		at := slices.IndexFunc(turns, func(t turn) bool { return !t.ready.After(time.Now()) })
		if at >= 0 && (next || len(running) == 0) {
			model := turns[at].model
			turns, next = slices.Delete(turns, at, at+1), false
			running = append(running, model)
			asked[model]++
			since[model] = time.Now()
			q := question{task: c.task.Name, purpose: purpose, model: model, asWell: len(running) > 1}
			go func() {
				var value T
				var err error
				q.note(ctx, func(used *tokens) (any, error) {
					ctx, cancel := context.WithTimeout(ctx, c.task.Timeout+c.shared.Wait)
					defer cancel()
					value, err = ask(ctx, model, used)
					return value, err
				})
				answers <- answer{model, value, err}
			}()
		}
		wait := c.task.Patience
		if len(running) > 0 && late && !lite(running[len(running)-1]) {
			wait /= 2 // somebody has waited for a while already
		}
		if len(running) == 0 {
			if len(turns) == 0 {
				return none, fmt.Errorf("%w: Gemini is overloaded, please try again in a minute", domain.ErrUnavailable)
			}
			wait = time.Until(slices.MinFunc(turns, func(a, b turn) int { return a.ready.Compare(b.ready) }).ready)
		}
		select {
		case <-ctx.Done():
			return none, ctx.Err()
		case <-time.After(wait):
			if len(running) > 0 {
				newest := running[len(running)-1]
				c.shared.tooSlow(newest, time.Since(since[newest]))
				late, next = true, true
			}
		case a := <-answers:
			if ctx.Err() != nil {
				return none, ctx.Err()
			}
			running, next = slices.DeleteFunc(running, func(model string) bool { return model == a.model }), true
			if a.err == nil {
				for _, model := range running { // in vain, and now we know for how long
					if waited := time.Since(since[model]); waited >= c.task.Patience {
						c.shared.tooSlow(model, waited)
					}
				}
				c.shared.answered(a.model, time.Since(since[a.model]), c.task.Patience)
				return a.value, nil
			}
			if hopeless(a.err) {
				return none, a.err
			}
			if errors.Is(a.err, context.DeadlineExceeded) {
				c.shared.tooSlow(a.model, c.task.Timeout)
			}
			delay := c.shared.failed(a.model, a.err)
			slog.WarnContext(ctx, "gemini model failed", "model", a.model, "err", brief(a.err), "again_in", delay)
			if delay > 0 && delay <= longestWait && asked[a.model] < 2 {
				turns = append(turns, turn{a.model, time.Now().Add(delay)})
			}
		}
	}
}

// lite reports whether a model has hundreds of free requests a day. After such a one, nobody asks the next model early: with half of the patience, 3.5
// Flash-Lite had 2.5 s for what takes it 3.4 s, and two or three models with 20 requests a day were asked in vain.
func lite(model string) bool { return strings.HasSuffix(model, "-lite") }

// turns returns the models in their order. Slow ones come last, and those without quota not at all, unless they have some soon.
func (c *Client) turns() []turn {
	now := time.Now()
	c.shared.mu.Lock()
	defer c.shared.mu.Unlock()
	var awake, slow []turn
	for _, model := range c.task.Models {
		t, rest := turn{model, c.shared.closed[model]}, c.shared.slow[model]
		switch {
		case t.ready.After(now.Add(longestWait)):
		case rest.until.After(now) && rest.waited >= c.task.Patience:
			slow = append(slow, t)
		default:
			awake = append(awake, t)
		}
	}
	return append(awake, slow...)
}

// tooSlow makes a model rest that has not answered for some time.
func (g *Gemini) tooSlow(model string, waited time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now, r := time.Now(), g.slow[model]
	if now.After(r.until) { // otherwise another question has noticed it at the same time
		takes, longest := shortRest, longestRest
		if lite(model) {
			takes, longest = shortLite, longestLite
		}
		if now.Sub(r.until) < longest {
			takes = min(2*r.takes, longest)
		}
		r = rest{until: now.Add(takes), takes: takes}
		slog.Info("gemini model is asked last for a while", "model", model, "for", takes)
	}
	r.waited = max(r.waited, waited)
	g.slow[model] = r
}

// answered ends the rest of a model that is fast again. One that has only been fast enough for a patient question is asked first by those
// that have as much patience, and the others still ask it last.
func (g *Gemini) answered(model string, took, patience time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, resting := g.slow[model]
	switch {
	case !resting:
	case took < g.hurry || !time.Now().Before(r.until):
		delete(g.slow, model)
	default:
		r.waited = min(took, patience-1) // it can also win after the patience was over, when the others are even slower
		g.slow[model] = r
	}
}

// failed remembers when the model has quota again, and says how long to wait for a second try, or 0.
func (g *Gemini) failed(model string, err error) time.Duration {
	var api genai.APIError
	if !errors.As(err, &api) {
		return 0
	}
	var delay time.Duration
	switch api.Code {
	case 504:
		g.tooSlow(model, forever)
	case 503: // a sudden high demand can be over after a moment, but not for the next questions
		g.tooSlow(model, forever)
		return time.Second
	case 404: // retired, or not for this key
		delay = 24 * time.Hour
	case 429: // the requests of this minute, or those of the whole day
		for _, detail := range api.Details {
			text, _ := detail["retryDelay"].(string)
			if d, err := time.ParseDuration(text); err == nil {
				delay = d
			}
		}
	}
	if delay > 0 {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.closed[model] = time.Now().Add(delay)
	}
	return delay
}

// usedUp explains that none of the models has requests left.
func (g *Gemini) usedUp(models []string) error {
	if len(models) == 0 {
		return fmt.Errorf("%w: no Gemini model is configured for this", domain.ErrUnavailable)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	back := g.closed[models[0]]
	for _, model := range models {
		if g.closed[model].Before(back) {
			back = g.closed[model]
		}
	}
	return fmt.Errorf("%w: the free Gemini requests are used up, and there are new ones in %s", domain.ErrUnavailable, roughly(time.Until(back)))
}

// brief leaves out the instructions and links that Google adds to its errors.
func brief(err error) string {
	var api genai.APIError
	if !errors.As(err, &api) {
		return err.Error()
	}
	message, _, _ := strings.Cut(api.Message, ".")
	return fmt.Sprintf("%d %s", api.Code, message)
}

func roughly(d time.Duration) string {
	if d < 2*time.Hour {
		return fmt.Sprintf("%d minutes", int(d.Minutes())+1)
	}
	return fmt.Sprintf("%d hours", int(d.Hours())+1)
}

// hopeless reports whether the other models would fail as well: the question is refused, or the key.
func hopeless(err error) bool {
	var api genai.APIError
	if errors.As(err, &api) {
		return api.Code == 401 || api.Code == 403 || api.Code == 400 && strings.Contains(api.Message, "API key")
	}
	return errors.Is(err, domain.ErrInvalid)
}
