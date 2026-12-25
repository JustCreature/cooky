package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	partnerA = 101
	partnerB = 102
	stranger = 999
)

// telegramFake keeps messages for the bot and records what it sends.
type telegramFake struct {
	mu      sync.Mutex
	nextID  int
	inbox   []map[string]any
	sent    []string
	failing map[int64]bool // chats that cannot be reached
	hangUp  atomic.Bool    // drop connections without an answer
}

func (f *telegramFake) receive(from int64, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.inbox = append(f.inbox, map[string]any{"update_id": f.nextID, "message": map[string]any{
		"from": map[string]any{"id": from}, "chat": map[string]any{"id": from, "type": "private"}, "text": text,
	}})
}

func (f *telegramFake) fail(chats ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failing = map[int64]bool{}
	for _, id := range chats {
		f.failing[id] = true
	}
}

func (f *telegramFake) messages() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.sent, "\n")
}

func (f *telegramFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Offset int    `json:"offset"`
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}
	if f.hangUp.Load() {
		panic(http.ErrAbortHandler)
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	reply := func(ok bool, result any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "result": result, "description": "blocked"})
	}
	if strings.HasSuffix(r.URL.Path, "/sendMessage") {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.failing[in.ChatID] {
			reply(false, nil)
			return
		}
		f.sent = append(f.sent, fmt.Sprintf("to %d: %s", in.ChatID, in.Text))
		reply(true, map[string]any{})
		return
	}
	time.Sleep(10 * time.Millisecond) // a very short long poll
	f.mu.Lock()
	defer f.mu.Unlock()
	updates := []map[string]any{}
	for _, u := range f.inbox {
		if u["update_id"].(int) >= in.Offset {
			updates = append(updates, u)
		}
	}
	reply(true, updates)
}

// runJobs starts the bot and the alerts, and stops them before the database closes.
func (k kitchen) runJobs(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.app.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (k kitchen) waitForMessage(t *testing.T, text string) {
	t.Helper()
	eventually(t, fmt.Sprintf("message %q", text), func() bool { return strings.Contains(k.remote.telegram.messages(), text) })
}

func TestCookingWishFromTelegramReachesTheScreen(t *testing.T) {
	k := start(t)
	feed, stop := k.hub.Subscribe()
	defer stop()
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/cook ramen")
	k.waitForMessage(t, "to 101: Spicy Miso Ramen is on the kitchen screen (2 servings, about 25 min).")
	k.waitForMessage(t, "• Ramen noodles 200 g")

	if event := <-feed; event.Type != "recipes" {
		t.Errorf("published %q, want recipes", event.Type)
	}
	recipe := call[domain.Recipe](t, k, http.MethodGet, "/api/recipes/1", nil)
	if recipe.SourceType != "telegram" {
		t.Errorf("source = %q", recipe.SourceType)
	}
}

func TestTasksFromTelegram(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"kind":"task","text":"Take out the compost"}`, nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerB, "remind me about the compost please")
	k.waitForMessage(t, "to 102: Added to the kitchen tasks: Take out the compost")
	k.remote.telegram.receive(partnerB, "/task Buy foil")
	k.waitForMessage(t, "Buy foil")
	if got := call[home](t, k, http.MethodGet, "/api/home", nil); titles(got.Tasks) != "Buy foil, Take out the compost" {
		t.Errorf("tasks = %q", titles(got.Tasks))
	}
	if models := strings.Join(k.remote.gemini.models, ","); models != "fast" {
		t.Errorf("understood by %s, want the fast model", models)
	}
	k.remote.gemini.set("", map[string]int{"fast": 503})
	k.remote.telegram.receive(partnerB, "something else")
	k.waitForMessage(t, "Gemini is overloaded")
}

func TestStrangersAreIgnored(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.telegram.receive(stranger, "/task Open the door")
	k.remote.telegram.receive(partnerA, "/start") // handled after the stranger's message
	k.waitForMessage(t, "to 101: Hi!")
	if sent := k.remote.telegram.messages(); strings.Contains(sent, "to 999") {
		t.Errorf("answered a stranger: %s", sent)
	}
	if got := call[home](t, k, http.MethodGet, "/api/home", nil); len(got.Tasks) != 0 {
		t.Errorf("a stranger created %+v", got.Tasks)
	}
}

func TestTimerAlertIsSentOnce(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.timer(t, 2, "start", 0)
	k.remote.telegram.fail(partnerB) // one person blocked the bot
	k.runJobs(t)

	const alert = "to 101: ⏰ Spicy Miso Ramen: Simmer broth is done!"
	k.clock.Advance(11 * time.Minute)
	time.Sleep(1200 * time.Millisecond) // one check of the timers
	if sent := k.remote.telegram.messages(); sent != "" {
		t.Fatalf("alert came early: %s", sent)
	}
	k.clock.Advance(time.Minute)
	k.waitForMessage(t, alert)

	k.timer(t, 2, "adjust", 60) // more time means a second alert, but only one
	k.clock.Advance(time.Minute)
	eventually(t, "second alert", func() bool { return strings.Count(k.remote.telegram.messages(), alert) == 2 })
	time.Sleep(1200 * time.Millisecond)
	if n := strings.Count(k.remote.telegram.messages(), alert); n != 2 {
		t.Errorf("sent %d alerts, want 2", n)
	}
}

func TestBotTokenStaysOutOfTheLog(t *testing.T) {
	var log lockedBuffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	k := start(t)
	k.remote.telegram.hangUp.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	k.app.Run(ctx) // a failed connection is reported together with its address
	if !strings.Contains(log.String(), "telegram polling failed") {
		t.Errorf("no polling error in the log: %s", log.String())
	}
	if strings.Contains(log.String(), "secret-token") {
		t.Errorf("the token is in the log: %s", log.String())
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
