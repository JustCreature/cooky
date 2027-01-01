package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/telegram"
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
	refused int            // messages to those chats
	offset  int            // the bot has all updates before this one
	hangUp  atomic.Bool    // drop connections without an answer
}

func (f *telegramFake) receive(from int64, text string) {
	f.send(from, map[string]any{"text": text})
}

// send delivers a message with any content to the bot.
func (f *telegramFake) send(from int64, message map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	if message["from"] == nil {
		message["from"] = map[string]any{"id": from, "first_name": "Alex"}
	}
	message["chat"] = map[string]any{"id": from, "type": "private"}
	f.inbox = append(f.inbox, map[string]any{"update_id": f.nextID, "message": message})
}

// addPhoto gives Telegram another photo and returns its file id.
func (f *remote) addPhoto(data []byte) string {
	id := "photo-" + strconv.Itoa(int(f.photoIDs.Add(1)))
	f.photos.Store(id, data)
	return id
}

func (f *remote) telegramFile(w http.ResponseWriter, r *http.Request) {
	if data, ok := f.photos.Load(path.Base(r.URL.Path)); ok {
		_, _ = w.Write(data.([]byte))
		return
	}
	if strings.HasSuffix(r.URL.Path, "/photo") {
		_, _ = w.Write(f.photo)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/huge") {
		_, _ = w.Write(make([]byte, telegram.MaxFile+1))
		return
	}
	_, _ = io.WriteString(w, "telegram video")
}

func (f *telegramFake) fail(chats ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failing = map[int64]bool{}
	for _, id := range chats {
		f.failing[id] = true
	}
}

func (f *telegramFake) progress() (offset, refused int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.offset, f.refused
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
		FileID string `json:"file_id"`
	}
	if f.hangUp.Load() {
		panic(http.ErrAbortHandler)
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	reply := func(ok bool, result any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "result": result, "description": "blocked"})
	}
	if strings.HasSuffix(r.URL.Path, "/getFile") {
		reply(true, map[string]any{"file_path": "files/" + in.FileID})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/sendMessage") {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.failing[in.ChatID] {
			f.refused++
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
	f.offset = in.Offset
	updates := []map[string]any{}
	for _, u := range f.inbox {
		if u["update_id"].(int) >= in.Offset {
			updates = append(updates, u)
		}
	}
	reply(true, updates)
}

// runJobs starts the bot, the alerts and the import of memories, and stops them before the database closes. A test that wants another round has
// to stop the first one.
func (k kitchen) runJobs(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.app.Run(ctx)
	}()
	stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

// eventually is patient: starting the fake yt-dlp takes seconds on a busy computer, and with the race detector, the barcodes of three photos take ten.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (k kitchen) waitForMessage(t *testing.T, text string) {
	t.Helper()
	defer func() {
		if t.Failed() {
			t.Logf("messages of the bot:\n%s", k.remote.telegram.messages())
		}
	}()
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
	k.remote.gemini.set(does(t, "", "", `task {"title":"Take out the compost"}`), nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerB, "remind me about the compost please")
	k.waitForMessage(t, "to 102: Added to the tasks: Take out the compost")
	k.remote.telegram.receive(partnerB, "/task Buy foil")
	k.waitForMessage(t, "Buy foil")
	if got := call[home](t, k, http.MethodGet, "/api/home", nil); titles(got.Tasks) != "Buy foil, Take out the compost" {
		t.Errorf("tasks = %q", titles(got.Tasks))
	}
	if models := strings.Join(k.remote.gemini.models, ","); models != "first" {
		t.Errorf("understood by %s, want one question to the best model", models)
	}
	k.remote.gemini.set("", down(503))
	k.remote.telegram.receive(partnerB, "something else")
	k.waitForMessage(t, "Gemini is overloaded")
}

func TestCommandsMayHaveLineBreaksAndTheNameOfTheBot(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/cook\nramen with\nsoft-boiled eggs")
	k.waitForMessage(t, "Spicy Miso Ramen is on the kitchen screen")
	if asked := k.remote.gemini.asked; !strings.Contains(asked, `ramen with\nsoft-boiled eggs`) || strings.Contains(asked, "/cook") {
		t.Errorf("Gemini was asked %s", asked)
	}
	k.remote.telegram.receive(partnerA, " /Task@KitchenBot\tBuy foil")
	k.waitForMessage(t, "Added to the kitchen tasks: Buy foil")
	k.remote.telegram.receive(partnerA, "/task@KitchenBot")
	k.waitForMessage(t, "to 101: Hi!")
	if models := strings.Join(k.remote.gemini.models, ","); models != "first" {
		t.Errorf("asked %s, want only the recipe model", models)
	}
}

func TestManyMessagesAreAnsweredAFewAtATime(t *testing.T) {
	const messages, atATime = 6, 4
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.remote.gemini.gate = make(chan struct{})
	release := sync.OnceFunc(func() { close(k.remote.gemini.gate) })
	defer release()
	for range messages {
		k.remote.telegram.receive(partnerA, "/cook ramen")
	}
	k.runJobs(t)
	eventually(t, "the first recipes", func() bool { return k.remote.gemini.waiting.Load() == atATime })
	eventually(t, "the bot to look for new messages", func() bool {
		offset, _ := k.remote.telegram.progress()
		return offset == messages+1
	})
	time.Sleep(50 * time.Millisecond) // more requests would arrive now
	if n := k.remote.gemini.waiting.Load(); n != atATime {
		t.Errorf("%d requests at the same time, want %d", n, atATime)
	}
	release()
	eventually(t, "all answers", func() bool {
		return strings.Count(k.remote.telegram.messages(), "is on the kitchen screen") == messages
	})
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

const alert = "to 101: ⏰ Spicy Miso Ramen: Simmer broth is done!"

func TestTimerAlertIsSentOnce(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.timer(t, 2, "start", 0)
	k.remote.telegram.fail(partnerB) // one person blocked the bot
	k.runJobs(t)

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

func TestOvertimeDoesNotRepeatTheAlert(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.timer(t, 2, "start", 0)
	k.clock.Advance(12*time.Minute + 1400*time.Millisecond) // the fraction changes the end time below
	feed, stop := k.hub.Subscribe()
	defer stop()
	k.runJobs(t)
	k.waitForMessage(t, alert)
	<-feed // the alert is recorded

	k.timer(t, 2, "adjust", -60)
	time.Sleep(1200 * time.Millisecond) // one check of the timers
	if n := strings.Count(k.remote.telegram.messages(), alert); n != 1 {
		t.Errorf("%d alerts after removing a minute, want 1", n)
	}
	k.timer(t, 2, "pause", 0)
	k.clock.Advance(10 * time.Second)
	k.timer(t, 2, "start", 0)
	time.Sleep(1200 * time.Millisecond)
	if n := strings.Count(k.remote.telegram.messages(), alert); n != 1 {
		t.Errorf("%d alerts after a break, want 1", n)
	}
}

func TestFailedAlertIsSentLater(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.timer(t, 2, "start", 0)
	k.clock.Advance(12 * time.Minute)
	k.remote.telegram.fail(partnerA, partnerB)
	k.runJobs(t)
	eventually(t, "the first attempt", func() bool {
		_, refused := k.remote.telegram.progress()
		return refused == 2
	})
	k.remote.telegram.fail() // everyone can be reached again
	time.Sleep(1200 * time.Millisecond)
	if sent := k.remote.telegram.messages(); sent != "" {
		t.Errorf("tried again without a break: %s", sent)
	}
	k.clock.Advance(10 * time.Second)
	k.waitForMessage(t, alert)
}

func TestBotTokenStaysOutOfTheLog(t *testing.T) {
	var log lockedBuffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	k := startAlone(t) // the log is global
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
