package app_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const operatorQuestion = "You are the assistant of Kitchen Hub"

// plan is an answer of Gemini to the assistant: calls like "GET /api/shopping" with an optional body after a space, and a reply.
// With both, the reply is final.
func plan(t *testing.T, reply string, readMessages int, calls ...string) string {
	t.Helper()
	list := []map[string]any{}
	for _, c := range calls {
		method, rest, _ := strings.Cut(c, " ")
		path, body, _ := strings.Cut(rest, " ")
		list = append(list, map[string]any{"method": method, "path": path, "body": json.RawMessage(cmp.Or(body, "{}"))})
	}
	out, err := json.Marshal(map[string]any{"calls": list, "final": reply != "", "read_messages": readMessages, "reply": reply})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestTheBodyOfACallCanBeText(t *testing.T) {
	k := start(t)
	eggs := product("Eggs", "have")
	eggs["default_unit"], eggs["grams_per_piece"] = "pcs", 60
	id := k.addProduct(t, eggs).ID
	body := fmt.Sprintf(`{"date":"2026-12-25","person":"person1","meal":"breakfast","product_id":%d,"amount":2}`, id)
	quoted, _ := json.Marshal(body)
	k.remote.gemini.set(`{"heard":"I had two eggs, twice","kind":"app","text":"","minutes":0,"language":"en"}`, nil)
	k.operate(plan(t, "Logged.", 0, "POST /api/macros/diary "+body, "POST /api/macros/diary "+string(quoted)))
	call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": "I had two eggs, twice"})
	diary := call[[]domain.MacroEntry](t, k, http.MethodGet, "/api/macros/diary?date=2026-12-25", nil)
	if len(diary) != 2 {
		t.Fatalf("diary = %+v, want two entries", diary)
	}
	for _, entry := range diary {
		if entry.Amount != "2 pcs (120 g)" { // and not 2 g, because nobody has said a unit
			t.Errorf("logged %s of %s", entry.Amount, entry.Name)
		}
	}
}

// operate makes Gemini classify every message as "other" and then answer the assistant with these plans, one after another.
func (k kitchen) operate(plans ...string) {
	k.remote.gemini.mu.Lock()
	defer k.remote.gemini.mu.Unlock()
	k.remote.gemini.reply = func(question string) string {
		switch {
		case strings.Contains(question, "Classify a message"):
			return `{"kind":"other","text":""}`
		case !strings.Contains(question, operatorQuestion):
			return ""
		case len(plans) == 0:
			return `{"calls":[],"read_messages":0,"reply":"too many questions"}`
		}
		next := plans[0]
		plans = plans[1:]
		return next
	}
}

func TestTheAssistantUsesTheApp(t *testing.T) {
	k := start(t)
	k.need(t, "Milk")
	k.runJobs(t)
	k.remote.telegram.receive(partnerB, "/list")
	k.waitForMessage(t, "to 102: Shopping list:\n• Milk")

	k.operate(
		plan(t, "", 0, "GET /api/fridge/products", "GET /api/secret", "POST /api/macros/diary {}"),
		plan(t, "", 0, `POST /api/macros/diary {"date":"`+today+`","person":"person2","meal":"lunch","name":"Döner","macros":{"kcal":650,"protein":35,"fat":28,"carbs":60},"source":"estimate","confidence":55}`),
		plan(t, "Logged: Döner, about 650 kcal.", 0),
	)
	k.remote.telegram.receive(partnerB, "I had a döner for lunch")
	k.waitForMessage(t, "to 102: Logged: Döner, about 650 kcal.")
	if got := k.diary(t); got != "person2 lunch Döner  650" {
		t.Errorf("diary = %q", got)
	}
	asked := strings.ReplaceAll(k.remote.gemini.askedAbout(operatorQuestion), `\`, "") // JSON inside JSON
	for _, want := range []string{
		"POST /api/macros/diary: Log what somebody ate",       // it knows the endpoints
		"PATCH /api/macros/diary/{id}: Correct a diary entry", // also new ones
		`You talk with "person2", whose first name is Alex`,
		"It is Friday, 2026-12-25",
		`"from":"you","text":"Shopping list:n• Milk`, // the message before
		"GET /api/fridge/productsnStatus 200: []",
		`GET /api/shopping: [{"id":1,"name":"Milk"`, // what the app shows
		"GET /api/secretnStatus 404: there is no such endpoint",
		"POST /api/macros/diary {}nStatus 422",
		"2 of 3 calls did not succeed and changed nothing",
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("Gemini was not told %s", want)
		}
	}
	if strings.Contains(asked, "/api/voice") || strings.Contains(asked, "/api/events") {
		t.Error("Gemini got endpoints that it cannot use")
	}
}

func TestTheAssistantReadsMoreMessagesWhenAsked(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	for i := range 12 {
		k.remote.telegram.receive(partnerA, fmt.Sprintf("/task Errand%02d", i))
		k.waitForMessage(t, fmt.Sprintf("Added to the kitchen tasks: Errand%02d", i))
	}
	k.operate(plan(t, "", 30), plan(t, "You had twelve errands.", 0))
	k.remote.telegram.receive(partnerA, "read the last 30 messages and sum them up")
	k.waitForMessage(t, "to 101: You had twelve errands.")

	var questions []string
	for _, q := range k.remote.gemini.all {
		if strings.Contains(q, operatorQuestion) {
			questions = append(questions, q)
		}
	}
	if len(questions) != 2 {
		t.Fatalf("%d questions, want 2", len(questions))
	}
	// Ten messages are five tasks with their replies.
	if first := questions[0]; strings.Contains(first, "/task Errand06") || !strings.Contains(first, "/task Errand07") {
		t.Error("the first question does not have exactly the last ten messages")
	}
	if !strings.Contains(questions[1], "/task Errand00") {
		t.Error("the second question does not have all messages")
	}
	if strings.Contains(k.remote.gemini.askedAbout("Classify a message"), "Errand06") {
		t.Error("the classification has more than ten messages")
	}
}

func TestTheAssistantAsksBeforeItDeletes(t *testing.T) {
	k := start(t)
	tofu := k.addProduct(t, product("Tofu", "have"))
	item := k.need(t, "Milk")["Milk"]
	remove := fmt.Sprintf("DELETE /api/fridge/products/%d", tofu.ID)
	k.runJobs(t)
	k.operate(plan(t, "", 0, remove, fmt.Sprintf("DELETE /api/shopping/%d", item)), plan(t, "", 0, remove), plan(t, "Really delete the tofu?", 0))
	k.remote.telegram.receive(partnerA, "throw the tofu and the milk off all lists")
	k.waitForMessage(t, "Really delete the tofu?")
	if got := k.stock(t); got != "Tofu have" {
		t.Errorf("fridge = %q before the answer", got)
	}
	if list := k.shopping(t); len(list) != 0 { // easy to add again
		t.Errorf("list = %+v", list)
	}
	k.operate(plan(t, "All gone.", 0, remove, "DELETE /api/recipes/1"), plan(t, "The tofu is gone.", 0)) // not everything succeeds
	k.remote.telegram.receive(partnerA, "yes")
	k.waitForMessage(t, "The tofu is gone.")
	if got := k.stock(t); got != "" {
		t.Errorf("fridge = %q after the answer", got)
	}
	if !strings.Contains(k.remote.gemini.askedAbout(operatorQuestion), "DELETE /api/recipes/1\\nNot done yet.") {
		t.Error("the yes also counted for something else")
	}

	endless := make([]string, 20)
	for i := range endless {
		endless[i] = plan(t, "", 0, "GET /api/recipes")
	}
	k.operate(endless...)
	k.remote.telegram.receive(partnerA, "do something endless")
	k.waitForMessage(t, "this needs too many steps")
}

func TestCorrectionsByVoice(t *testing.T) {
	k := start(t)
	tofu := k.addProduct(t, product("Tofu", "have"))
	body, err := json.Marshal(tofu.ProductDraft)
	if err != nil {
		t.Fatal(err)
	}
	const app = `{"heard":"The tofu has 150 calories","kind":"app","text":"","minutes":0,"language":"en"}`
	k.remote.gemini.when("You are the voice assistant", app)
	k.operate(plan(t, "Done. The tofu has 150 calories now.", 0, // no further question, because the call succeeds
		fmt.Sprintf("PUT /api/fridge/products/%d %s", tofu.ID, strings.Replace(string(body), `"kcal_100g":144`, `"kcal_100g":150`, 1))))
	reply := call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": "The tofu has 150 calories"})
	if reply.Text != "Done. The tofu has 150 calories now." || reply.Language != "en" {
		t.Errorf("reply = %+v", reply)
	}
	if p := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[0]; p.Kcal != 150 || p.Source != "manual" {
		t.Errorf("tofu = %+v", p)
	}
	if !strings.Contains(k.remote.gemini.askedAbout(operatorQuestion), "The reply is read aloud") {
		t.Error("Gemini does not know that the reply is spoken")
	}
	call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": "yes please"})
	if !strings.Contains(k.remote.gemini.askedAbout("You are the voice assistant"), "a moment ago: Done. The tofu") {
		t.Error("Gemini does not know what the yes belongs to")
	}
}

func TestABusyModelGetsASecondChance(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(503))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "remind me to water the basil")
	eventually(t, "the first question", func() bool { return k.remote.gemini.questions() == 1 })
	k.remote.gemini.set(`{"kind":"task","text":"Water the basil"}`, nil)
	k.waitForMessage(t, "Added to the kitchen tasks: Water the basil")
}

// A yes counts only for the question right before it, and not for long.
func TestAYesDoesNotCountForever(t *testing.T) {
	for name, meanwhile := range map[string]func(kitchen){
		"too late": func(k kitchen) { k.clock.Advance(6 * time.Minute) },
		"another message in between": func(k kitchen) {
			k.remote.telegram.receive(partnerA, "/list")
			k.waitForMessage(t, "to 101: The shopping list is empty")
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := start(t)
			tofu := k.addProduct(t, product("Tofu", "have"))
			remove := fmt.Sprintf("DELETE /api/fridge/products/%d", tofu.ID)
			k.runJobs(t)
			k.operate(plan(t, "", 0, remove), plan(t, "Really delete the tofu?", 0))
			k.remote.telegram.receive(partnerA, "throw the tofu away")
			k.waitForMessage(t, "Really delete the tofu?")
			meanwhile(k)
			k.operate(plan(t, "", 0, remove), plan(t, "Which one do you mean?", 0))
			k.remote.telegram.receive(partnerA, "yes")
			k.waitForMessage(t, "Which one do you mean?")
			if got := k.stock(t); got != "Tofu have" {
				t.Errorf("fridge = %q", got)
			}
		})
	}
}

func TestTheAssistantAsksBeforeItStopsCooking(t *testing.T) {
	k := start(t)
	k.cook(t, call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen))
	k.runJobs(t)
	stop := `POST /api/cooking/finish {"outcome":"abandoned"}`
	k.operate(plan(t, "", 0, stop, "POST /api/admin/backup"), plan(t, "Really stop cooking?", 0))
	k.remote.telegram.receive(partnerA, "forget the ramen")
	k.waitForMessage(t, "Really stop cooking?")
	if k.active(t).Session == nil {
		t.Fatal("the session is gone before the answer")
	}
	if asked := k.remote.gemini.askedAbout(operatorQuestion); !strings.Contains(asked, "POST /api/admin/backup\\nStatus 404") {
		t.Error("the assistant may make backups")
	}
	k.operate(plan(t, "Stopped.", 0, stop))
	k.remote.telegram.receive(partnerA, "yes")
	k.waitForMessage(t, "to 101: Stopped.")
	if k.active(t).Session != nil {
		t.Error("the session is still there after the yes")
	}
}

func TestAFailedMessageStaysInTheContext(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(500))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "log a croissant for me")
	k.waitForMessage(t, "to 101: Sorry, that did not work: ")
	k.remote.gemini.set("", nil)
	k.operate(plan(t, "Logged.", 0))
	k.remote.telegram.receive(partnerA, "try again")
	k.waitForMessage(t, "to 101: Logged.")
	asked := k.remote.gemini.askedAbout(operatorQuestion)
	if !strings.Contains(asked, "log a croissant for me") || strings.Contains(asked, "Sorry, that did not work") {
		t.Error("the context has not the message, or has the apology")
	}
}

func TestTheAssistantAnswersInTheLanguageOfTheKitchen(t *testing.T) {
	k := start(t)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", ramen)
	k.remote.gemini.when("They said: ist Reis ok?", `{"heard":"ist Reis ok?","kind":"answer","text":"Sì.","minutes":0}`)
	k.remote.gemini.when("They said: ich hatte Reis", `{"heard":"ich hatte Reis","kind":"app","text":"","minutes":0}`)
	k.remote.gemini.when("You are the assistant of Kitchen Hub", `{"calls":[],"final":false,"look":false,"read_messages":0,"reply":"Quanto?"}`)
	k.remote.gemini.when("You are the sous-chef", "Sì, va bene.")
	for language, name := range map[string]string{"en": "English", "it": "Italian"} {
		k.speak(t, language)
		for _, said := range []string{"ist Reis ok?", "ich hatte Reis"} {
			if reply := call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": said}); reply.Language != language {
				t.Errorf("%q in a kitchen that speaks %s: read aloud in %q", said, name, reply.Language)
			}
		}
		call[any](t, k, http.MethodPost, fmt.Sprintf("/api/recipes/%d/ask", recipe.ID), map[string]any{"messages": []map[string]any{{"role": "user", "text": "Geht auch Reis?"}}})
		for _, who := range []string{"You are the voice assistant", "You are the assistant of Kitchen Hub", "You are the sous-chef"} {
			if !strings.Contains(k.remote.gemini.askedAbout(who), "Always answer in "+name) {
				t.Errorf("%q was not told to answer in %s", who, name)
			}
		}
		if !strings.Contains(k.remote.gemini.askedAbout("You are the assistant of Kitchen Hub"), "Answer this message in "+name) {
			t.Errorf("the assistant was not reminded of %s after the messages before", name)
		}
	}
}

func TestQuestionsByVoiceHaveTheirOwnModels(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	asked := func() string {
		k.remote.gemini.mu.Lock()
		defer k.remote.gemini.mu.Unlock()
		models := strings.Join(k.remote.gemini.models, " ")
		k.remote.gemini.models = nil
		return models
	}
	k.remote.gemini.set(`{"heard":"Is there any milk?","kind":"app","text":"","minutes":0,"language":"en"}`, nil)
	k.operate(plan(t, "There is none.", 0), plan(t, "Still none.", 0))
	if reply := call[domain.VoiceReply](t, k, http.MethodPost, "/api/voice", map[string]any{"text": "Is there any milk?"}); reply.Text != "There is none." {
		t.Errorf("reply = %+v", reply)
	}
	if got := asked(); got != "fast spoken" {
		t.Errorf("by voice, %s were asked", got)
	}
	k.remote.telegram.receive(partnerA, "Is there any milk?")
	k.waitForMessage(t, "to 101: Still none.")
	if got := asked(); got != "fast first" {
		t.Errorf("in the chat, %s were asked", got)
	}
}
