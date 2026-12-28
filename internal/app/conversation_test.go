package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/JustCreature/cooky/internal/domain"
)

// talker is a fake of the Live API: the script talks to our server like Gemini does.
func talker(t *testing.T, script func(*geminiLine)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		line := &geminiLine{t: t, conn: conn}
		line.setup = line.hear("setup")
		line.send(`{"setupComplete":{}}`)
		script(line)
	}
}

// geminiLine is the connection from the side of Gemini.
type geminiLine struct {
	t     *testing.T
	conn  *websocket.Conn
	setup string
}

func (l *geminiLine) send(messages ...string) {
	for _, m := range messages {
		if err := l.conn.WriteMessage(websocket.TextMessage, []byte(m)); err != nil {
			l.t.Error(err)
		}
	}
}

// hear returns the next message of a kind.
func (l *geminiLine) hear(kind string) string {
	_ = l.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, raw, err := l.conn.ReadMessage()
		if err != nil {
			l.t.Errorf("waiting for %s: %v", kind, err)
			return ""
		}
		var message map[string]json.RawMessage
		if json.Unmarshal(raw, &message) == nil && message[kind] != nil {
			return string(message[kind])
		}
	}
}

// converse opens a conversation. It returns the connection and the status of the server.
func (k kitchen) converse(t *testing.T, first, origin string) (*websocket.Conn, int) {
	t.Helper()
	address := strings.Replace(k.URL, "http", "ws", 1) + "/api/voice/live?text=" + url.QueryEscape(first)
	conn, res, err := websocket.DefaultDialer.DialContext(t.Context(), address, http.Header{"Origin": {origin}})
	if res == nil {
		t.Fatal(err)
	}
	_ = res.Body.Close() // the connection stays open
	if err != nil {
		return nil, res.StatusCode
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, res.StatusCode
}

// happenings reads everything until the conversation ends, as "type text", and sound as "sound" with its size.
func happenings(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	var all []string
	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		kind, raw, err := conn.ReadMessage()
		if websocket.IsCloseError(err, websocket.CloseNormalClosure) {
			return strings.Join(all, "\n")
		}
		if err != nil {
			t.Fatalf("after %q: %v", all, err)
		}
		if kind == websocket.BinaryMessage {
			all = append(all, fmt.Sprintf("sound %d", len(raw)))
			continue
		}
		var e domain.VoiceEvent
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatal(err)
		}
		all = append(all, strings.TrimSpace(e.Type+" "+e.Text))
	}
}

func TestAConversationUsesTheKitchen(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.say(t, "next step")
	k.speak(t, "de")
	k.remote.live = talker(t, func(gemini *geminiLine) {
		if !strings.Contains(gemini.setup, "models/talker") || !strings.Contains(gemini.setup, "Simmer broth") || !strings.Contains(gemini.setup, "Always answer in German") {
			t.Errorf("setup = %s, want the model, the recipe and the language", gemini.setup)
		}
		if sound := gemini.hear("realtimeInput"); !strings.Contains(sound, `"data":"AQIDBA=="`) || !strings.Contains(sound, "rate=16000") {
			t.Errorf("sound = %s", sound)
		}
		gemini.send(`{"serverContent":{"inputTranscription":{"text":"Starte den Timer"}}}`,
			`{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"start","text":"Starte den Timer"}},
				{"id":"2","name":"kitchen","args":{"kind":"adjust","text":"five more minutes","minutes":5}}]}}`)
		for id, want := range []string{"Gestartet: Simmer broth, noch 12 Minuten", "noch 17 Minuten"} { // in this order
			if answer := gemini.hear("toolResponse"); !strings.Contains(answer, want) || !strings.Contains(answer, fmt.Sprintf(`"id":"%d"`, id+1)) {
				t.Errorf("answer = %s, want %s", answer, want)
			}
		}
		gemini.send(`{"serverContent":{"modelTurn":{"parts":[{"inlineData":{"mimeType":"audio/pcm;rate=24000","data":"AAAAAAAA"}}]},"outputTranscription":{"text":"Läuft."}}}`,
			`{"serverContent":{"interrupted":true}}`, `{"serverContent":{"turnComplete":true}}`,
			`{"serverContent":{"inputTranscription":{"text":"Danke"}}}`, `{"toolCall":{"functionCalls":[{"id":"3","name":"goodbye","args":{}}]}}`,
			`{"serverContent":{"outputTranscription":{"text":"Tschüss!"}}}`)
	})
	conn, _ := k.converse(t, "", k.URL)
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}
	want := "ready\nheard Starte den Timer\nsaid Läuft.\nsound 6\ninterrupted\nfinished\nheard Danke\nsaid Tschüss!\nend"
	if got := happenings(t, conn); got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
	if timer := k.active(t).Session.Timers[1]; timer.Status != domain.TimerRunning {
		t.Errorf("timer = %+v, want it running", timer)
	}
}

func TestATimerDoesNotWaitForTheConversation(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.remote.live = talker(t, func(gemini *geminiLine) {
		if told := gemini.hear("realtimeInput"); !strings.Contains(told, "has done that already") || !strings.Contains(told, "Step 2: Simmer broth") {
			t.Errorf("told = %s, want the result", told)
		}
		gemini.send(`{"toolCall":{"functionCalls":[{"id":"1","name":"goodbye","args":{}}]}}`)
	})
	conn, _ := k.converse(t, "next step", k.URL)
	if got := happenings(t, conn); got != "heard next step\nready\nend" {
		t.Errorf("events = %q", got)
	}
}

func TestWorkGoesOnAfterHangingUp(t *testing.T) {
	k := start(t)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(`{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"app","text":"I had a croissant","language":"en"}}]}}`)
		_, _, _ = gemini.conn.ReadMessage() // until our server hangs up
	})
	k.operate(plan(t, "Logged.", 0, `POST /api/macros/diary {"date":"2026-12-25","person":"person1","meal":"snack","name":"Croissant","macros":{"kcal":230,"protein":5,"fat":12,"carbs":26}}`))
	k.remote.gemini.gate = make(chan struct{})
	conn, _ := k.converse(t, "", k.URL)
	eventually(t, "the assistant thinks", func() bool { return k.remote.gemini.waiting.Load() == 1 })
	_ = conn.Close()
	time.Sleep(50 * time.Millisecond) // the server has noticed
	close(k.remote.gemini.gate)
	eventually(t, "the croissant is in the diary", func() bool {
		return len(call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date=2026-12-25", nil)) == 1
	})
}

func TestWhenGeminiCannotTalk(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	for first, want := range map[string]string{
		"":          "unavailable",
		"next step": "heard next step\nanswered Step 2: Simmer broth. Add stock and miso.", // and only one step further
	} {
		conn, _ := k.converse(t, first, k.URL)
		if got := happenings(t, conn); got != want {
			t.Errorf("%q = %q, want %q", first, got, want)
		}
	}
	if _, status := k.converse(t, "next step", "https://evil.example"); status != http.StatusForbidden {
		t.Errorf("another website = %d, want 403", status)
	}
	if done := k.active(t).Session.Timers; done[0].Status != domain.TimerDone || done[1].Status == domain.TimerDone {
		t.Errorf("timers = %+v, want one step done", done)
	}
}
