package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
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
	_ = l.conn.SetReadDeadline(time.Now().Add(8 * time.Second))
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
func (k kitchen) converse(t *testing.T, always bool, origin string) (*websocket.Conn, int) {
	t.Helper()
	address := strings.Replace(k.URL, "http", "ws", 1) + fmt.Sprintf("/api/voice/live?always=%v", always)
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
		_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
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
	k.send(t, http.MethodPut, "/api/household/person2/name", map[string]any{"name": "Kim"})
	k.remote.live = talker(t, func(gemini *geminiLine) {
		for _, want := range []string{"models/talker", "Simmer broth", "live Kim", "Always answer in German"} {
			if !strings.Contains(gemini.setup, want) {
				t.Errorf("setup = %s, want %q in it", gemini.setup, want)
			}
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
	conn, _ := k.converse(t, false, k.URL)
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

func TestTheNextConversationKnowsTheLastOne(t *testing.T) {
	k := start(t)
	answers := true
	var setups []string
	k.remote.live = talker(t, func(gemini *geminiLine) {
		setups = append(setups, gemini.setup)
		gemini.send(`{"serverContent":{"inputTranscription":{"text":"Is there "}}}`, `{"serverContent":{"inputTranscription":{"text":"any milk?"}}}`)
		if answers {
			gemini.send(`{"serverContent":{"outputTranscription":{"text":"Yes, a liter."}}}`)
		}
		gemini.send(`{"toolCall":{"functionCalls":[{"id":"1","name":"goodbye","args":{}}]}}`)
	})
	listen := func(always bool) (setup string) {
		t.Helper()
		conn, _ := k.converse(t, always, k.URL)
		if got := happenings(t, conn); !strings.HasSuffix(got, "end") {
			t.Errorf("events = %s", got)
		}
		return strings.ReplaceAll(setups[len(setups)-1], `\n`, "\n")
	}
	const before = "They: Is there any milk?\nYou: Yes, a liter."
	if setup := listen(false); strings.Contains(setup, before) || strings.Contains(setup, "always on") || !strings.Contains(setup, "models/talker") {
		t.Errorf("after a tap = %s", setup)
	}
	answers = false
	if setup := listen(true); !strings.Contains(setup, before) || !strings.Contains(setup, "always on") || !strings.Contains(setup, "models/listener") {
		t.Errorf("always on = %s, want the last conversation, the rules and another model", setup)
	}
	k.clock.Advance(4 * time.Minute) // nobody was meant in the second one, so the first one is still the last
	if setup := listen(true); !strings.Contains(setup, before) {
		t.Error("the last conversation was forgotten")
	}
	k.clock.Advance(2 * time.Minute)
	if setup := listen(true); strings.Contains(setup, before) {
		t.Error("Gemini gets a conversation of six minutes ago")
	}
}

// Two people talk in the kitchen, and the model often has something to say to that.
// What Gemini sends in a conversation.
const (
	finished  = `{"serverContent":{"turnComplete":true}}`
	goodbye   = `{"toolCall":{"functionCalls":[{"id":"9","name":"goodbye","args":{}}]}}`
	addButter = `{"bought_ids":[],"restock":[],"bought_extra":[],"add":[{"name":"Butter","quantity":"","store_category":"dairy"}],"stock":[]}`
)

func heard(text string) string {
	return fmt.Sprintf(`{"serverContent":{"inputTranscription":{"text":%q}}}`, text)
}

func said(text string) string {
	return fmt.Sprintf(`{"serverContent":{"modelTurn":{"parts":[{"inlineData":{"mimeType":"audio/pcm;rate=24000","data":"AAAA"}}]},"outputTranscription":{"text":%q}}}`, text)
}

func butter(id string) string {
	return `{"toolCall":{"functionCalls":[{"id":"` + id + `","name":"kitchen","args":{"kind":"shopping","text":"We need butter","language":"en"}}]}}`
}

func TestAMicrophoneThatIsAlwaysOnKeepsPrivateTalkPrivate(t *testing.T) {
	k := start(t)
	for heard, who := range map[string]string{"your mother": "private talk", "the salt": "private talk", "need butter": "an order", "any milk": "an order", "your day": "private talk", "it enough": "a question or an order"} {
		k.remote.gemini.pick(heard, who)
	}
	k.remote.gemini.doubt = "it enough" // then nothing happens, unless they say the name
	k.remote.gemini.when("Update a household", addButter)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("Did you call your mother?"), said("I do not make calls."), finished,
			said("I can only talk."), heard("Pass me the salt!"), finished, // the words come after the answer
			heard("And the salt mill."), butter("1")) // nobody has asked for that
		if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Nothing was done") {
			t.Errorf("answer = %s", answer)
		}
		gemini.send(finished, heard("We need "), heard("butter."), butter("2"), said("One moment."), finished, heard("How was your day?"))
		if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Butter") {
			t.Errorf("answer = %s", answer)
		}
		gemini.send(said("Butter is on the list."), finished, // people talk about something else by now, but want to know that
			heard("How was your day?"), said("Busy!"), finished, heard("Is there any milk?"), said("Yes."), finished,
			heard("Is it enough?"), said("Probably."), finished,
			heard("Jay, is it enough?"), said("Certainly."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	want := "ready\nheard We need butter.\nsaid One moment.\nsound 3\nfinished\nsaid Butter is on the list.\nsound 3\nfinished\nheard Is there any milk?\nsaid Yes.\nsound 3\nfinished\nheard Jay, is it enough?\nsaid Certainly.\nsound 3\nfinished\nend"
	if got := happenings(t, conn); got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
	if list := call[[]domain.ShoppingItem](t, k, http.MethodGet, "/api/shopping", nil); len(list) != 1 {
		t.Errorf("shopping list = %+v, want only the butter, and once", list)
	}
}

// Another model decides then. Only when it is certain, or when they say the name, the assistant answers.
func TestPrivateTalkWithoutTheDecisionModel(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", map[string]int{"decide": 503})
	k.remote.gemini.when("your mother", `{"meant":{"option":"assistant","sure":"likely"}}`)
	k.remote.gemini.when("on today", `{"meant":{"option":"assistant","sure":"certain"}}`)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("Did you call your mother?"), said("I do not make calls."), finished, heard("What is on today?"), said("Nothing."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	if got, want := happenings(t, conn), "ready\nheard What is on today?\nsaid Nothing.\nsound 3\nfinished\nend"; got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
}

// People talked about something else while the app was working, and then nobody heard the result.
func TestAResultIsSpokenAfterPrivateTalk(t *testing.T) {
	k := start(t)
	k.remote.gemini.pick("need butter", "an order")
	k.remote.gemini.pick("your day", "private talk")
	k.remote.gemini.when("Update a household", addButter)
	k.remote.gemini.gate, k.remote.gemini.gated = make(chan struct{}), "Update a household"
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("We need butter."), butter("1"), finished, heard("How was your day?"), said("Busy!"), finished)
		for range 500 {
			if k.remote.gemini.askedAbout("your day") != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		close(k.remote.gemini.gate)
		if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Butter") {
			t.Errorf("answer = %s", answer)
		}
		gemini.send(said("Butter is on the list."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	want := "ready\nheard We need butter.\nfinished\nsaid Butter is on the list.\nsound 3\nfinished\nend"
	if got := happenings(t, conn); got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
}

// When a result came while people were talking, the model answered to their talk and forgot the result.
func TestAForgottenResultIsSaidLater(t *testing.T) {
	k := start(t)
	k.remote.gemini.pick("need butter", "an order")
	k.remote.gemini.pick("your day", "private talk")
	k.remote.gemini.pick("no opinion", "What somebody has said")
	k.remote.gemini.when("Update a household", addButter)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("We need butter."), butter("1"), finished)
		if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Butter") {
			t.Errorf("answer = %s", answer)
		}
		gemini.send(heard("How was your day?"), said("I have "), said("no opinion on your day."), finished,
			heard("Busy."), said("<no "), said("speech>"), finished) // this is how a model writes that it stays silent
		if reminder := gemini.hear("realtimeInput"); !strings.Contains(reminder, "not heard this result yet") || !strings.Contains(reminder, "Butter") {
			t.Errorf("reminder = %s", reminder)
		}
		gemini.send(said("Butter is on the list."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	want := "ready\nheard We need butter.\nfinished\nsaid Butter is on the list.\nsound 3\nfinished\nend"
	if got := happenings(t, conn); got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
}

// Sometimes the Live API never sends the words of a sentence. An order was then judged by the private talk before it.
func TestAnOrderWhoseWordsNeverCome(t *testing.T) {
	k := start(t)
	k.remote.gemini.pick("need butter", "an order")
	k.remote.gemini.pick("your mother", "private talk")
	k.remote.gemini.when("Update a household", addButter)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		order := func(id string) {
			gemini.send(said("One moment."), butter(id), finished)
			if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Butter") {
				t.Errorf("answer = %s", answer)
			}
			gemini.send(said("Done."), finished)
		}
		gemini.send(heard("Did you call your mother?"), said("I do not make calls."), finished)
		order("1")
		gemini.send(heard("And your mother?")) // the model stays silent
		time.Sleep(3500 * time.Millisecond)    // long enough for another sentence
		order("2")
		gemini.send(goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	order := "\nsaid One moment.\nsound 3\nfinished\nsaid Done.\nsound 3\nfinished"
	if got, want := happenings(t, conn), "ready"+order+order+"\nend"; got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
	}
}

// The same with an answer: it was never heard, or judged by the private talk before it.
func TestAnAnswerWhoseWordsNeverCome(t *testing.T) {
	k := start(t)
	k.remote.gemini.pick("not make calls", "private talk")
	k.remote.gemini.pick("your mother", "private talk")
	k.remote.gemini.pick("Eight minutes", "an order")
	k.remote.gemini.pick("at the end", "an order")
	k.remote.gemini.pick("no phone", "an order")
	k.remote.gemini.likely = "no phone" // that is not enough without the words
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(said("I do not make calls."), finished, said("I have no phone."), finished, said("Eight "), said("minutes."), finished,
			heard("Did you call your mother?"), said("I do not make calls."), finished,
			heard("And your mother?")) // the model stays silent
		time.Sleep(3500 * time.Millisecond) // long enough for another sentence, also when the computer is busy
		gemini.send(said("Salt it at the end."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	want := "ready\nsaid Eight minutes.\nsound 6\nfinished\nsaid Salt it at the end.\nsound 3\nfinished\nend"
	if got := happenings(t, conn); got != want {
		t.Errorf("events =\n%s\nwant\n%s", got, want)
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
	conn, _ := k.converse(t, false, k.URL)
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
	conn, _ := k.converse(t, true, k.URL)
	if got := happenings(t, conn); got != "unavailable" {
		t.Errorf("events = %q", got)
	}
	if _, status := k.converse(t, false, "https://evil.example"); status != http.StatusForbidden {
		t.Errorf("another website = %d, want 403", status)
	}
}

// Models repeat a call sometimes, and then two more minutes were four.
// The silent answer to the second one, or the next result, was once enough to forget a result that nobody had heard.
func TestTheSameCallTwiceIsDoneOnce(t *testing.T) {
	k := start(t)
	eggs := func(id, minutes string) string {
		return `{"toolCall":{"functionCalls":[{"id":"` + id + `","name":"kitchen","args":{"kind":"adjust","text":"more time for the eggs","timer":"Eggs","minutes":` + minutes + `}}]}}`
	}
	k.startTimer(t, "Eggs", 300)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		for _, c := range [][3]string{{"1", "2", "Eggs: 7 minutes left."}, {"2", "2", "nothing more was done. Eggs: 7 minutes left."}, {"3", "1", "Eggs: 8 minutes left."}} {
			gemini.send(eggs(c[0], c[1]))
			if answer := gemini.hear("toolResponse"); !strings.Contains(answer, c[2]) {
				t.Errorf("answer = %s, want %s", answer, c[2])
			}
		}
		if reminder := gemini.hear("realtimeInput"); !strings.Contains(reminder, "Eggs: 7 minutes left. Eggs: 8 minutes left.") {
			t.Errorf("reminder = %s", reminder)
		}
		gemini.send(goodbye)
	})
	conn, _ := k.converse(t, false, k.URL)
	happenings(t, conn)
	k.expectTimers(t, "at the end", "Eggs 480")
}

// "Ten minutes for the pasta, and Kim had 100 g of Gouda" is a timer and a meal, and the timer once took the words away from the meal.
func TestTwoWishesInOneSentence(t *testing.T) {
	const sentence = "Ten minutes for the pasta and Kim had 100 grams of sky, er."
	timer := `{"id":"1","name":"kitchen","args":{"kind":"timer","text":"ten minutes for the pasta","timer":"Pasta","minutes":10}}`
	meal := `{"id":"2","name":"kitchen","args":{"kind":"app","text":"Kim had 100 g of skyr"}}`
	for name, calls := range map[string][]string{"in one message": {timer + "," + meal}, "one after the other": {timer, meal}} {
		t.Run(name, func(t *testing.T) {
			k := atHome(t)
			k.operate(does(t, "", "", `eat {"food":"skyr","meal":"lunch","person2":"100 g"}`))
			k.remote.live = talker(t, func(gemini *geminiLine) {
				gemini.send(heard(sentence))
				for _, c := range calls {
					gemini.send(`{"toolCall":{"functionCalls":[` + c + `]}}`)
				}
				for range 2 {
					gemini.hear("toolResponse")
				}
				gemini.send(said("Done."), finished, goodbye)
			})
			conn, _ := k.converse(t, false, k.URL)
			happenings(t, conn)
			k.expectTimers(t, "pasta", "Pasta 600")
			if got := k.diary(t); got != "person2 lunch Skyr Natur (Milbona) 100 g 144" {
				t.Errorf("diary = %s", got)
			}
			if seen := k.everything(); !strings.Contains(seen, "The microphone has heard: "+sentence) || !strings.Contains(seen, "do only what the message says") {
				t.Error("the assistant does not know what was really said, or that it is not all for it")
			}
		})
	}
}

// People say it again when nothing seems to happen, and then a second portion was in the diary. The model also shortens what they say.
func TestWhatPeopleRepeatWhileTheyWaitIsDoneOnce(t *testing.T) {
	k := atHome(t)
	app := func(id, text string) string {
		return `{"toolCall":{"functionCalls":[{"id":"` + id + `","name":"kitchen","args":{"kind":"app","text":"` + text + `"}}]}}`
	}
	k.operate(does(t, "", "", `eat {"food":"skyr","meal":"lunch","person1":"100 g","again":true}`), does(t, "", "", `eat {"food":"skyr","meal":"lunch","person1":"50 g","again":true}`))
	k.remote.gemini.gate, k.remote.gemini.gated = make(chan struct{}), operatorQuestion
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("Alex had 100 grams of the sky"), heard("er for lunch."), app("1", "Alex had 100 g of skyr for lunch"))
		for range 500 {
			if k.remote.gemini.waiting.Load() > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		gemini.send(heard("I said, Alex had 100 grams of skyr for lunch."), app("2", "Alex had 100 g of the skyr for lunch"), heard("And 50 grams more."), app("3", "Alex had 50 g of skyr for lunch"))
		time.Sleep(50 * time.Millisecond)
		close(k.remote.gemini.gate)
		for _, want := range []string{"Logged for lunch: Skyr Natur (Milbona), 100 g for Alex", "the same call again, so nothing more was done. Logged for lunch", "Skyr Natur (Milbona), 50 g for Alex"} {
			if answer := gemini.hear("toolResponse"); !strings.Contains(answer, want) {
				t.Errorf("answer = %s, want %s", answer, want)
			}
		}
		gemini.send(said("Done."), finished, goodbye)
	})
	conn, _ := k.converse(t, false, k.URL)
	happenings(t, conn)
	if got, want := k.diary(t), "person1 lunch Skyr Natur (Milbona) 100 g 144\nperson1 lunch Skyr Natur (Milbona) 50 g 72"; got != want {
		t.Errorf("diary =\n%s\nwant\n%s", got, want)
	}
	if seen := k.everything(); !strings.Contains(seen, "The microphone has heard: Alex had 100 grams of the skyer for lunch.") {
		t.Error("the assistant does not know what was really said")
	}
}

// "No, only 50 g": the model said "One moment" and did nothing, until somebody said the next sentence.
func TestTheModelIsRemindedOfWhatItHasPromised(t *testing.T) {
	k := start(t)
	k.startTimer(t, "Eggs", 300)
	more := `{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"adjust","text":"two more minutes for the eggs","timer":"Eggs","minutes":2}}]}}`
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(said("One moment."), finished, heard("Two more minutes "), heard("for the eggs.")) // the words can come later than the reaction
		if reminder := gemini.hear("realtimeInput"); !strings.Contains(reminder, "you have not called kitchen") || !strings.Contains(reminder, "Two more minutes for the eggs.") {
			t.Errorf("reminder = %s", reminder)
		}
		gemini.send(said("One "), more, said("moment."), finished) // this time, it does what it says
		if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Eggs: 7 minutes left.") {
			t.Errorf("answer = %s", answer)
		}
		gemini.send(said("Seven minutes."), finished, heard("Thank you."), said("You are welcome."), finished)
		time.Sleep(3500 * time.Millisecond) // longer than it may keep people waiting
		gemini.send(goodbye)
	})
	conn, _ := k.converse(t, false, k.URL)
	happenings(t, conn)
	k.expectTimers(t, "at the end", "Eggs 420")
	var reminded []string
	for _, e := range k.journal(t, "reminded") {
		reminded = append(reminded, fmt.Sprint(e["text"]))
	}
	if len(reminded) != 1 {
		t.Errorf("reminded of %q, want only of the first sentence", reminded)
	}
}

// The same with a microphone that is always on. The doorman did not know about the promise, and held back the words that came late, or what the model did then.
func TestAPromiseIsKeptAlthoughPeopleTalk(t *testing.T) {
	more := `{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"adjust","text":"two more minutes for the eggs","timer":"Eggs","minutes":2}}]}}`
	for name, c := range map[string]struct {
		says []string
		want string
	}{
		"the words come first": {[]string{heard("Two more minutes for the eggs."), said("One moment."), finished}, "ready\nheard Two more minutes for the eggs.\nsaid One moment.\nsound 3\nfinished"},
		"the words come later": {[]string{said("One moment."), finished, heard("Two more minutes "), heard("for the eggs.")}, "ready\nsaid One moment.\nsound 3\nfinished\nheard Two more minutes\nheard for the eggs."},
	} {
		t.Run(name, func(t *testing.T) {
			k := start(t)
			for heard, who := range map[string]string{"Two more minutes": "an order", "One moment": "an order", "your day": "private talk"} {
				k.remote.gemini.pick(heard, who)
			}
			k.startTimer(t, "Eggs", 300)
			k.remote.live = talker(t, func(gemini *geminiLine) {
				gemini.send(c.says...)
				if reminder := gemini.hear("realtimeInput"); !strings.Contains(reminder, "you have not called kitchen") || !strings.Contains(reminder, "Two more minutes for the eggs.") {
					t.Errorf("reminder = %s", reminder)
				}
				gemini.send(heard("How was your day?"), more)
				if answer := gemini.hear("toolResponse"); !strings.Contains(answer, "Eggs: 7 minutes left.") {
					t.Errorf("answer = %s", answer)
				}
				gemini.send(finished, goodbye)
			})
			conn, _ := k.converse(t, true, k.URL)
			if got := happenings(t, conn); !strings.HasPrefix(got, c.want) || strings.Contains(got, "your day") {
				t.Errorf("events =\n%s\nwant\n%s", got, c.want)
			}
			k.expectTimers(t, "at the end", "Eggs 420")
		})
	}
}

// Whatever people say right after an answer whose words never came can still be private.
func TestTalkAfterAnAnswerWithoutItsWords(t *testing.T) {
	k := start(t)
	k.remote.gemini.pick("Eight minutes", "an order")
	k.remote.gemini.pick("your mother", "private talk")
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(said("Eight minutes."), finished, heard("Did you call "), heard("your mother?"), said("I do not make calls."), finished, goodbye)
	})
	conn, _ := k.converse(t, true, k.URL)
	if got := happenings(t, conn); strings.Contains(got, "call") {
		t.Errorf("the screen shows private talk:\n%s", got)
	}
}

// "All five timers are ready" was said five times.
func TestWhatIsWantedTogetherIsAnsweredOnce(t *testing.T) {
	k := start(t)
	timer := func(minutes int) string {
		return fmt.Sprintf(`{"id":"%d","name":"kitchen","args":{"kind":"timer","text":"three timers","minutes":%d}}`, minutes, minutes)
	}
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("Set timers for three, four and five minutes."), `{"toolCall":{"functionCalls":[`+timer(3)+`,`+timer(4)+`]}}`, `{"toolCall":{"functionCalls":[`+timer(5)+`]}}`)
		for i, want := range [][]string{{"SILENT", "Timer, 3 minutes"}, {"SILENT", "Timer 2, 4 minutes"}, {"WHEN_IDLE", "Timer, 3 minutes", "Timer 2, 4 minutes", "Timer 3, 5 minutes"}} {
			answer := gemini.hear("toolResponse")
			for _, part := range want {
				if !strings.Contains(answer, part) {
					t.Errorf("answer %d = %s, want %s", i+1, answer, part)
				}
			}
		}
		gemini.send(said("All three are running."), finished, goodbye)
	})
	conn, _ := k.converse(t, false, k.URL)
	happenings(t, conn)
	k.expectTimers(t, "at the end", "Timer 180, Timer 2 240, Timer 3 300")
}
