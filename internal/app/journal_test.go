package app_test

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/journal"
)

// noted is an event of the journal.
type noted map[string]any

// journal returns the events of some kinds, or all of them.
func (k kitchen) journal(t *testing.T, kinds ...string) []noted {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(k.dir, "journal", today+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var all []noted
	for line := range bytes.Lines(raw) {
		var e noted
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		for _, kind := range kinds {
			if e["kind"] == kind {
				all = append(all, e)
			}
		}
		if len(kinds) == 0 {
			all = append(all, e)
		}
	}
	return all
}

var (
	changing = regexp.MustCompile(`\(\d+\.\d s\)|[0-9a-f]{16}\.jpg`)
	requests = regexp.MustCompile(` request=[0-9a-f]{8}`)
)

// timeline is what "cooky journal" prints, without the times that are different in every test.
func (k kitchen) timeline(t *testing.T) string {
	t.Helper()
	var out strings.Builder
	if err := k.app.Journal.Print(&out, "", "", ""); err != nil {
		t.Fatal(err)
	}
	return changing.ReplaceAllString(requests.ReplaceAllString(out.String(), ""), "…")
}

// stay waits until our server hangs up.
func (l *geminiLine) stay() {
	_ = l.conn.SetReadDeadline(time.Time{})
	for {
		if _, _, err := l.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (k kitchen) ended(t *testing.T, conversations int) {
	t.Helper()
	eventually(t, "the end of the conversation", func() bool { return len(k.journal(t, journal.Ended)) == conversations })
}

func TestTheJournalOfAConversation(t *testing.T) {
	k := start(t)
	k.remote.gemini.when(operatorQuestion, addButter)
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("How long do "), heard("eggs take?"), said("Eight "), said("minutes."), finished, // nothing in the app knows about this answer
			heard("We need batter."), `{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"app","text":"We need butter"}}]}}`)
		gemini.hear("toolResponse")
		gemini.send(`{"toolCall":{"functionCalls":[{"id":"2","name":"kitchen","args":{"kind":"app","text":"We need butter"}}]}}`)
		gemini.hear("toolResponse")
		gemini.hear("realtimeInput") // nobody has heard the result
		gemini.send(said("Butter is on"), `{"serverContent":{"interrupted":true}}`, heard("Thanks!"), goodbye, said("Bye!"), finished)
		gemini.stay()
	})
	conn, res, err := websocket.DefaultDialer.DialContext(t.Context(), strings.Replace(k.URL, "http", "ws", 1)+"/api/voice/live?page=%23cook/12", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close() // the connection stays open
	defer func() { _ = conn.Close() }()
	happenings(t, conn)
	k.ended(t, 1)
	want := `Friday, 2026-12-25

18:42:00  conversation started mode=tapped model=talker page=#cook/12
18:42:00    gemini task=live purpose=Start to talk model=talker …
18:42:00    heard “How long do eggs take?”
18:42:00    said “Eight minutes.”
18:42:00    heard “We need batter.”
18:42:00    call app input={"kind":"app","text":"We need butter"}
18:42:00      gemini task=hurried purpose=You are the assistant of Kitchen Hub, the kitchen app of two people, person1 and… model=spoken … answer={"actions":[{"do":"shopping","need":[{"name":"Butter","amount":"","category":"dairy"}]}],"reply":"","rest":""}
18:42:00      app POST /api/actions/shopping body={"need":[{"amount":"","category":"dairy","name":"Butter"}]} status=200 result={"done":true,"text":"On the shopping list: Butter."} …
18:42:00      reply “On the shopping list: Butter.” …
18:42:00    repeated call input={"kind":"app","text":"We need butter"}
18:42:00    reminded “On the shopping list: Butter.”
18:42:00    said “Butter is on”
18:42:00    interrupted
18:42:00    heard “Thanks!”
18:42:00    said “Bye!”
18:42:00    conversation ended reason=goodbye calls=2 … sound_ms=0 loudest_percent=0
`
	if got := k.timeline(t); got != want {
		t.Errorf("timeline =\n%s\nwant\n%s", got, want)
	}
}

// Private talk is only in the journal, and there it is marked.
func TestPrivateTalkInTheJournal(t *testing.T) {
	for name, words := range map[string]bool{"with its words": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			k := start(t)
			k.app.Journal.Private = words
			for heard, who := range map[string]string{"your mother": "private talk", "need butter": "an order"} {
				k.remote.gemini.pick(heard, who)
			}
			k.remote.gemini.when(operatorQuestion, addButter)
			k.remote.live = talker(t, func(gemini *geminiLine) {
				gemini.send(heard("Did you call your mother?"), said("I do not "), said("make calls."), butter("1"), finished)
				gemini.hear("toolResponse")
				gemini.send(heard("We need butter."), butter("2"), finished)
				gemini.hear("toolResponse")
				gemini.send(said("Done."), finished, heard("She is ill.")) // the model stays silent
				time.Sleep(200 * time.Millisecond)
			})
			conn, _ := k.converse(t, true, k.URL)
			if seen := happenings(t, conn); strings.Contains(seen, "mother") || strings.Contains(seen, "ill") || strings.Contains(seen, "calls") {
				t.Errorf("the screen shows private talk:\n%s", seen)
			}
			k.ended(t, 1)

			var private, public []string
			for _, e := range k.journal(t, journal.Heard, journal.Said, journal.Call) {
				line := fmt.Sprint(e["kind"], " ", cmp.Or(e["text"], e["length"]))
				if e["private"] == true {
					private = append(private, line)
				} else {
					public = append(public, line)
				}
			}
			want := []string{"heard Did you call your mother?", "said I do not make calls.", "call We need butter", "heard She is ill."}
			if !words {
				want = []string{"heard 25", "said 20", "call 14", "heard 11"}
			}
			if got := strings.Join(private, "\n"); got != strings.Join(want, "\n") {
				t.Errorf("private =\n%s\nwant\n%s", got, strings.Join(want, "\n"))
			}
			if got := strings.Join(public, "\n"); !strings.Contains(got, "heard We need butter.") || strings.Contains(got, "mother") {
				t.Errorf("public =\n%s", got)
			}
			judged := k.journal(t, journal.Judged)
			if len(judged) != 2 || judged[0]["meant"] != "other" || judged[0]["confidence"] != 0.9 || judged[0]["let_through"] != nil || judged[1]["let_through"] != true {
				t.Errorf("judged = %v", judged)
			}

			var remembered int
			if err := k.conn.QueryRowContext(t.Context(), "SELECT count(*) FROM chat_messages WHERE text LIKE '%mother%' OR text LIKE '% ill%'").Scan(&remembered); err != nil || remembered != 0 {
				t.Errorf("%d messages with private talk, %v", remembered, err)
			}
			k.remote.gemini.set(`{"heard":"Is there any milk?","kind":"answer","text":"Yes."}`, nil)
			k.remote.gemini.when(operatorQuestion, plan(t, "Yes.", 0))
			k.say(t, "Is there any milk?")
			if asked := k.remote.gemini.askedAbout("You are the voice assistant") + k.seen(); strings.Contains(asked, "mother") || strings.Contains(asked, "make calls") {
				t.Error("a question to Gemini has private talk in it")
			}

			// Somebody does not want to keep the words any more.
			if count, err := k.app.Journal.ForgetPrivate(); err != nil || words && count != 4 || !words && count != 0 {
				t.Errorf("forgot %d, %v", count, err)
			}
			raw, _ := os.ReadFile(filepath.Join(k.dir, "journal", today+".jsonl"))
			if strings.Contains(string(raw), "mother") || strings.Contains(string(raw), "make calls") || strings.Contains(string(raw), "ill.") {
				t.Errorf("the words are still there:\n%s", raw)
			}
			if got := k.timeline(t); strings.Count(got, "private") != 4 || !strings.Contains(got, "heard “We need butter.”") {
				t.Errorf("timeline =\n%s", got)
			}
			if left, _ := filepath.Glob(filepath.Join(k.dir, "journal", "*.new")); len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

func TestTheJournalSaysWhyNothingCameOfAConversation(t *testing.T) {
	k := start(t)
	conn, _ := k.converse(t, true, k.URL)
	happenings(t, conn)
	k.ended(t, 1)
	k.remote.live = talker(t, func(gemini *geminiLine) { _, _, _ = gemini.conn.ReadMessage() })
	conn, _ = k.converse(t, true, k.URL)
	if err := conn.WriteMessage(websocket.BinaryMessage, bytes.Repeat([]byte{0, 0x40}, 1600)); err != nil { // then Gemini hangs up
		t.Fatal(err)
	}
	happenings(t, conn)
	k.ended(t, 2)
	k.remote.live = talker(t, (*geminiLine).stay)
	conn, _ = k.converse(t, false, k.URL)
	_ = conn.Close()
	k.ended(t, 3)
	var got []string
	for _, e := range k.journal(t, journal.Ended) {
		got = append(got, fmt.Sprint(e["reason"], " ", e["calls"], " ", e["sound_ms"], " ms ", e["loudest_percent"], "%"))
	}
	if strings.Join(got, ", ") != "no model 0 0 ms 0%, the connection broke 0 100 ms 50%, the screen is gone 0 0 ms 0%" {
		t.Errorf("reasons = %s", strings.Join(got, ", "))
	}
}

func TestTheJournalOfAChat(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.gemini.when(groceriesOf, `{"products":[`+strings.Replace(tomatoes, `"photos":[0]`, `"photos":[1]`, 1)+`]}`)
	k.photograph(t, "/fridge", "", misoCode, "")
	k.waitForMessage(t, "In the fridge now")

	k.operate(plan(t, "", 0, "GET /api/recipes", "DELETE /api/fridge/products/1", "POST /api/shopping {}", `POST /api/shopping {"name":"Milk"}`), plan(t, "Really delete it?", 0))
	k.remote.telegram.receive(partnerB, "throw the miso away and get milk")
	k.waitForMessage(t, "to 102: Really delete it?")

	k.remote.gemini.unplanned()
	k.remote.gemini.set("", down(500))
	k.remote.telegram.receive(partnerA, "log a croissant")
	k.waitForMessage(t, "to 101: Sorry, that did not work")
	k.remote.telegram.receive(partnerB, "/feedback that was wrong")
	k.waitForMessage(t, "to 102: 📝 Stored, thank you.")
	k.remote.gemini.set("", nil)
	k.operate(plan(t, "This is miso.", 0))
	k.photograph(t, "What is that?", "", misoCode)
	k.waitForMessage(t, "to 101: This is miso.")

	got := k.timeline(t)
	for _, want := range []string{
		"\n18:42:00  message person=person1 “[2 photos] /fridge”\n18:42:00    photo photo=" + today + "/… barcode=" + misoCode + "\n",
		"    open food facts barcode=" + misoCode + ` answer={"status":1,"product":{`,
		"    gemini task=looking purpose=These photos show what a household has just bought, and \"text\" is what they wrot… model=first … answer={\"products\":[",
		`    stored product={"id":2,"name":"Tomaten"`,
		"    reply “🧺 In the fridge now:",
		"\n18:42:00  message person=person2 “throw the miso away and get milk”\n",
		"    app GET /api/recipes body={} status=200 result=[] …\n",
		"    app DELETE /api/fridge/products/1 body={} waits for a yes\n",
		"    app POST /api/shopping body={} status=422 result={",
		`    app POST /api/shopping body={"name":"Milk"} not called` + "\n",
		"    reply “Really delete it?” …\n",
		"  message person=person1 “log a croissant”\n",
		"  message person=person1 “[1 photo] What is that?”\n18:42:00    photo photo=" + today + "/… barcode=" + misoCode + "\n",
		"    reply “Sorry, that did not work: ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if events := k.journal(t, journal.Changed); len(events) != 0 {
		t.Errorf("nobody has changed anything by hand: %v", events)
	}
	failed := k.journal(t, journal.Reply)[2]
	if !strings.Contains(fmt.Sprint(failed["error"]), "overloaded") {
		t.Errorf("reply = %v, want the error", failed)
	}
	messages, feedback := k.journal(t, journal.Message), k.journal(t, journal.Feedback)
	if len(feedback) != 1 || feedback[0]["about_request"] != messages[1]["request"] || feedback[0]["request"] != messages[3]["request"] {
		t.Errorf("feedback = %v, want it to be about %v", feedback, messages[1])
	}

	// The photos are there, and only we can read them.
	photos := k.journal(t, journal.Seen)
	if len(photos) != 3 || photos[0]["photo"] != photos[2]["photo"] {
		t.Fatalf("photos = %v, want the last one to be the first one again", photos)
	}
	for _, p := range photos {
		info, err := os.Stat(filepath.Join(k.dir, "journal", "photos", fmt.Sprint(p["photo"])))
		if err != nil || info.Size() == 0 || info.Mode().Perm() != 0o600 {
			t.Errorf("photo %v: %v, %v", p, info, err)
		}
	}
	if info, err := os.Stat(filepath.Join(k.dir, "journal")); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder: %v, %v", info, err)
	}
}

func TestTheJournalKnowsWhatPeopleChangeByHand(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"heard":"We need butter and milk","kind":"app","text":""}`, nil)
	k.operate(plan(t, "Both are on the list.", 0, `POST /api/shopping {"name":"Butter"}`))
	k.say(t, "We need butter and milk")
	body, _ := json.Marshal(map[string]any{"name": "Milk"})
	if status, _ := k.roundTrip(t, http.MethodPost, "/api/shopping", bytes.NewReader(body), http.Header{"X-Page": {"#fridge"}, "Content-Type": {"application/json"}}); status != http.StatusNoContent {
		t.Fatalf("status = %d", status)
	}
	k.send(t, http.MethodDelete, "/api/shopping/99", nil)
	k.shopping(t) // looking changes nothing
	call[any](t, k, http.MethodPost, "/api/feedback", map[string]any{"text": "It forgot the milk", "page": "#fridge"})

	got := k.timeline(t)
	want := []string{
		"  by hand say POST /api/voice body={\"text\":\"We need butter and milk\"} status=200 …\n18:42:00    heard “We need butter and milk”\n18:42:00    gemini task=quick",
		"    understood as={\"heard\":\"We need butter and milk\",\"kind\":\"app\",",
		"    app POST /api/shopping body={\"name\":\"Butter\"} status=204 …",
		"    reply “Both are on the list.” …\n\n",
		"\n18:42:00  by hand add-shopping-item POST /api/shopping page=#fridge body={\"name\":\"Milk\"} status=204 …\n",
		"\n18:42:00  by hand delete-shopping-item DELETE /api/shopping/99 status=404 error=not found …\n",
	}
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in\n%s", w, got)
		}
	}
	changes, feedback := k.journal(t, journal.Changed), k.journal(t, journal.Feedback)
	if len(changes) != 4 || len(feedback) != 1 || feedback[0]["about_request"] != changes[0]["request"] {
		t.Errorf("feedback = %v, want it to be about the first of %v", feedback, changes)
	}
}

// By voice, feedback is a request itself. It is about the one before.
func TestSpokenFeedbackIsAboutTheRequestBefore(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"heard":"That was wrong","kind":"app","text":""}`, nil)
	k.operate(plan(t, "Logged.", 0), plan(t, "Stored.", 0, `POST /api/feedback {"text":"That was wrong"}`))
	k.say(t, "I had a toast")
	k.say(t, "That was wrong, write that down as feedback")
	changes, feedback := k.journal(t, journal.Changed), k.journal(t, journal.Feedback)
	if len(changes) != 2 || len(feedback) != 1 || feedback[0]["about_request"] != changes[0]["request"] || feedback[0]["request"] != changes[1]["request"] {
		t.Errorf("feedback = %v of %v", feedback, changes)
	}
}

func TestNoSecretsInTheJournal(t *testing.T) {
	k := start(t)
	k.connectMusic(t)
	header := http.Header{"Cookie": {"session=biscuit"}, "Authorization": {"Bearer passport"}, "Content-Type": {"application/json"}}
	for method, path := range map[string]string{http.MethodGet: "/api/music/callback?code=good&state=guess", http.MethodPost: "/api/music/control/pause"} {
		k.roundTrip(t, method, path, nil, header)
	}
	label, sound := photo(t, ""), append([]byte("RIFF....WAVE"), bytes.Repeat([]byte("hum"), 500)...)
	k.remote.gemini.set(tomatoesFound, nil)
	for path, body := range map[string]map[string]any{
		"/api/fridge/scan": {"photo": label}, "/api/uploads": {"photo": label}, "/api/memories/photo": {"photo": label, "text": "Us"},
		"/api/voice": {"audio": sound}, "/api/feedback/transcript": {"audio": sound}, "/api/shopping": {"name": "test-key and secret-token", "Photo": label},
	} {
		k.send(t, http.MethodPost, path, body)
	}
	k.roundTrip(t, http.MethodPost, "/api/uploads", strings.NewReader(`{"photo":"`+base64.StdEncoding.EncodeToString(label)), header) // half of a request
	k.remote.telegram.hangUp.Store(true)                                                                                              // errors of the bot can have its token in them
	k.runJobs(t)
	time.Sleep(50 * time.Millisecond)

	if changes := k.journal(t, journal.Changed); len(changes) != 8 {
		t.Errorf("%d changes, want 8: %v", len(changes), changes)
	}
	raw, err := os.ReadFile(filepath.Join(k.dir, "journal", today+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]string{
		"the key of Gemini": "test-key", "the token of the bot": "secret-token", "a calendar": "/secret/basic.ics", "a cookie": "biscuit", "a header": "passport",
		"a sign-in": "code=", "a token of Spotify": "access-", "another one": "refresh-", "a photo": base64.StdEncoding.EncodeToString(label)[:40],
		"a recording": base64.StdEncoding.EncodeToString(sound)[:40],
	} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%s is in the journal:\n%s", name, raw)
		}
	}
	if !strings.Contains(string(raw), `"photo":"`+today+`/`) || !strings.Contains(string(raw), `"audio":"2016 characters"`) {
		t.Errorf("no word about the photos and recordings:\n%s", raw)
	}
	files := 0
	_ = filepath.WalkDir(filepath.Join(k.dir, "journal", "photos"), func(_ string, d fs.DirEntry, _ error) error {
		if !d.IsDir() {
			files++
		}
		return nil
	})
	if files != 1 {
		t.Errorf("%d photos, want the only one once", files)
	}
}

const tomatoesFound = `{"found":true,"name":"Tomaten","barcode":"","category":"produce","default_unit":"g","kcal_100g":18,"basis":"estimate","confidence":82}`

func TestOldJournalsAreDeleted(t *testing.T) {
	k := start(t)
	dir := filepath.Join(k.dir, "journal")
	write := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"2026-09-25.jsonl", "2026-09-26.jsonl", "photos/2026-09-25/a.jpg", "photos/2026-09-26/b.jpg", "2025-01-01.jsonl.1.new", "notes.txt"} {
		write(name)
	}
	k.runJobs(t)
	left := func() string {
		var names []string
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
			if name, _ := filepath.Rel(dir, path); d != nil && !d.IsDir() && name != today+".jsonl" {
				names = append(names, name)
			}
			return nil
		})
		return strings.Join(names, " ")
	}
	const want = "2026-09-26.jsonl notes.txt photos/2026-09-26/b.jpg" // 90 days ago
	eventually(t, "the old files are gone", func() bool { return left() == want })
}

// The kitchen has to work when nobody can write.
func TestAKitchenWithoutAJournal(t *testing.T) {
	k := start(t, file{"journal", "not a folder"})
	call[domain.ShoppingItem](t, k, http.MethodPost, "/api/shopping", map[string]any{"name": "Milk"})
	k.remote.gemini.set(tomatoesFound, nil)
	if status, answer := k.send(t, http.MethodPost, "/api/fridge/scan", map[string]any{"photo": photo(t, "")}); status != http.StatusOK {
		t.Errorf("scan = %d %s", status, answer)
	}
	k.remote.live = talker(t, func(gemini *geminiLine) { gemini.send(heard("Hi"), said("Hello!"), finished, goodbye) })
	conn, _ := k.converse(t, false, k.URL)
	if got := happenings(t, conn); !strings.Contains(got, "said Hello!") {
		t.Errorf("events = %s", got)
	}
}

// Without a call, an answer can be wrong, too, or missing. Feedback was then about an older request.
func TestFeedbackIsAboutAConversationWithoutACall(t *testing.T) {
	k := start(t)
	k.operate(plan(t, "Logged.", 0))
	k.remote.gemini.set(`{"heard":"I had a toast","kind":"app","text":""}`, nil)
	k.say(t, "I had a toast") // the older request
	k.remote.gemini.pick("your mother", "private talk")
	feedback := `{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"app","text":"The egg time was wrong"}}]}}`
	talks := map[string]struct {
		always bool
		says   []string
	}{
		"an answer":             {false, []string{heard("How long do eggs take?"), said("An hour."), finished}},
		"no answer":             {false, []string{heard("How long do eggs take?")}},
		"no answer to its name": {true, []string{heard("Jay, how long do eggs take?")}},
		"private talk":          {true, []string{heard("Did you call your mother?"), said("I do not make calls."), finished}},
		"spoken feedback":       {false, []string{heard("The egg time was wrong, write that down."), said("One moment."), feedback, finished}},
	}
	ended := 0
	talk := func(name string) (conversation any) {
		t.Helper()
		k.remote.live = talker(t, func(gemini *geminiLine) {
			gemini.send(talks[name].says...)
			if name == "spoken feedback" {
				gemini.hear("toolResponse")
			}
			gemini.send(goodbye)
		})
		conn, _ := k.converse(t, talks[name].always, k.URL)
		happenings(t, conn)
		ended++
		k.ended(t, ended)
		return k.journal(t, journal.Ended)[ended-1]["conversation"]
	}
	about := func() string {
		t.Helper()
		all := k.journal(t, journal.Feedback)
		last := all[len(all)-1]
		return fmt.Sprint(last["about_request"], " ", last["about_conversation"])
	}
	type it struct{}
	complain := func() string {
		t.Helper()
		call[it](t, k, http.MethodPost, "/api/feedback", map[string]any{"text": "The egg time was wrong"})
		return about()
	}

	toast := fmt.Sprint(k.journal(t, journal.Changed)[0]["request"], " <nil>")
	if talk("private talk"); complain() != toast {
		t.Errorf("after private talk, feedback is about %s, want the toast %s", about(), toast)
	}
	for _, name := range []string{"an answer", "no answer", "no answer to its name"} {
		if want := fmt.Sprint("<nil> ", talk(name)); complain() != want {
			t.Errorf("after %s, feedback is about %s, want %s", name, about(), want)
		}
	}
	eggs := fmt.Sprint("<nil> ", talk("an answer"))
	k.operate(plan(t, "Stored.", 0, `POST /api/feedback {"text":"The egg time was wrong"}`))
	if talk("spoken feedback"); about() != eggs {
		t.Errorf("spoken feedback is about %s, want %s", about(), eggs)
	}
}

// Without the words of private talk, a call by name that got no answer is still readable: it was meant for the assistant.
func TestACallByNameIsNotPrivate(t *testing.T) {
	k := start(t)
	k.app.Journal.Private = false
	k.remote.live = talker(t, func(gemini *geminiLine) { // stays silent
		gemini.send(heard("Jay, how long do eggs take?"))
		time.Sleep(2600 * time.Millisecond) // long enough for another sentence
		gemini.send(heard("She is ill."))
		time.Sleep(2600 * time.Millisecond)
		gemini.send(heard("Jay, "), heard("are you there?"))
	})
	conn, _ := k.converse(t, true, k.URL)
	if seen := happenings(t, conn); strings.Contains(seen, "eggs") {
		t.Errorf("the screen shows what nobody has answered:\n%s", seen)
	}
	k.ended(t, 1)
	var got []string
	for _, e := range k.journal(t, journal.Heard) {
		got = append(got, fmt.Sprint(cmp.Or(e["text"], e["length"]), " ", e["private"]))
	}
	if want := "Jay, how long do eggs take? <nil>, 11 true, Jay, are you there? <nil>"; strings.Join(got, ", ") != want {
		t.Errorf("heard = %s, want %s", strings.Join(got, ", "), want)
	}
}
