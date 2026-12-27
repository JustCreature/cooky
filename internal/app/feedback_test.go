package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const transcriptOf = "Write down what is said in a recording"

// collected lists the stored feedback as "source sender page: text".
func (k kitchen) collected(t *testing.T) string {
	t.Helper()
	var list string
	if err := k.conn.QueryRowContext(t.Context(),
		"SELECT coalesce(group_concat(source || ' ' || sender || ' ' || page || ': ' || text, char(10) ORDER BY id), '') FROM feedback").Scan(&list); err != nil {
		t.Fatal(err)
	}
	return list
}

func TestFeedbackFromTheScreen(t *testing.T) {
	k := start(t)
	call[any](t, k, http.MethodPost, "/api/feedback", map[string]any{"text": " The timer is too small \n", "page": "#cook/12"})
	call[any](t, k, http.MethodPost, "/api/feedback", map[string]any{"text": "Таймер слишком маленький"})
	for name, text := range map[string]string{"nothing": "", "blank": "  \n", "a novel": strings.Repeat("ä", 5001)} {
		if code, _ := k.send(t, http.MethodPost, "/api/feedback", map[string]any{"text": text}); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	if got := k.collected(t); got != "app  #cook/12: The timer is too small\napp  : Таймер слишком маленький" {
		t.Errorf("feedback = %q", got)
	}
	var at time.Time
	if err := k.conn.QueryRowContext(t.Context(), "SELECT created_at FROM feedback").Scan(&at); err != nil || !at.Equal(k.clock.Now()) {
		t.Errorf("time = %s, %v", at, err)
	}
}

func TestFeedbackIsAddressed(t *testing.T) {
	k := start(t)
	for _, text := range []string{"Too small", "Too loud", "Too slow"} {
		call[any](t, k, http.MethodPost, "/api/feedback", map[string]any{"text": text, "page": "#home"})
	}
	list := func(query string) string {
		t.Helper()
		var out []string
		for _, f := range call[[]domain.Feedback](t, k, http.MethodGet, "/api/feedback"+query, nil) {
			state := "open"
			if f.AddressedAt != nil {
				state = "done " + f.AddressedAt.Format(time.DateOnly) + " " + f.PullRequest
			}
			out = append(out, fmt.Sprintf("%d %s %s: %s", f.ID, f.Page, f.Text, strings.TrimSpace(state)))
		}
		return strings.Join(out, "\n")
	}
	const pr = "https://github.com/JustCreature/cooky/pull/36"
	call[any](t, k, http.MethodPatch, "/api/feedback/1", map[string]any{"addressed": true, "pr_url": pr})
	call[any](t, k, http.MethodPatch, "/api/feedback/3", map[string]any{"addressed": true}) // without any work, for example a question
	if got := list(""); got != "3 #home Too slow: done "+today+"\n2 #home Too loud: open\n1 #home Too small: done "+today+" "+pr {
		t.Errorf("feedback =\n%s", got)
	}
	if got := list("?open=true"); got != "2 #home Too loud: open" {
		t.Errorf("open feedback = %s", got)
	}
	call[any](t, k, http.MethodPatch, "/api/feedback/1", map[string]any{"addressed": false, "pr_url": pr}) // it did not help
	if got := list("?open=true"); got != "2 #home Too loud: open\n1 #home Too small: open" {
		t.Errorf("open again = %s", got)
	}
	for name, c := range map[string]struct {
		id, code int
		url      string
	}{"no such feedback": {9, 404, pr}, "a script": {1, 422, "javascript:alert(1)//github.com/a/b/pull/1"}, "another website": {1, 422, "https://example.com/a/b/pull/1"}} {
		if code, _ := k.send(t, http.MethodPatch, fmt.Sprintf("/api/feedback/%d", c.id), map[string]any{"addressed": true, "pr_url": c.url}); code != c.code {
			t.Errorf("%s = %d, want %d", name, code, c.code)
		}
	}
}

func TestSpokenFeedbackIsWrittenDownFirst(t *testing.T) {
	k := start(t)
	sound := map[string]any{"audio": []byte("RIFF....WAVE")}
	k.remote.gemini.when(transcriptOf, `{"text":" The list jumps around. "}`)
	if got := call[map[string]string](t, k, http.MethodPost, "/api/feedback/transcript", sound)["text"]; got != "The list jumps around." {
		t.Errorf("transcript = %q", got)
	}
	k.remote.gemini.when(transcriptOf, `{"text":""}`)
	for name, body := range map[string]map[string]any{"silence": sound, "no recording": {"audio": []byte("hello")}} {
		if code, _ := k.send(t, http.MethodPost, "/api/feedback/transcript", body); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	if got := k.collected(t); got != "" {
		t.Errorf("feedback = %q, want nothing before somebody saves it", got)
	}
}

func TestFeedbackFromTelegram(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/feedback the bot is slow, see https://youtu.be/dQw4w9WgXcQ")
	k.waitForMessage(t, "to 101: 📝 Stored, thank you.")

	// Alone, the command makes the next message feedback, whatever it says. The other person is not affected.
	k.remote.telegram.receive(partnerB, "/feedback")
	k.remote.telegram.receive(partnerB, "https://youtu.be/dQw4w9WgXcQ does not play")
	k.waitForMessage(t, "to 102: What does not work well")
	k.waitForMessage(t, "to 102: 📝 Stored, thank you.")
	want := "telegram Alex : the bot is slow, see https://youtu.be/dQw4w9WgXcQ\ntelegram Alex : https://youtu.be/dQw4w9WgXcQ does not play"
	if got := k.collected(t); got != want {
		t.Errorf("feedback = %q, want %q", got, want)
	}
	if n := len(k.media(t)); n != 0 {
		t.Errorf("%d videos, want none", n)
	}

	for name, meanwhile := range map[string]func(){
		"too late":                 func() { k.clock.Advance(11 * time.Minute) },
		"after another command":    func() { k.remote.telegram.receive(partnerA, "/list") },
		"only the next one counts": func() { k.remote.telegram.receive(partnerA, "It is too dark") },
	} {
		k.remote.telegram.receive(partnerA, "/feedback")
		eventually(t, name, func() bool {
			return strings.HasSuffix(strings.TrimSpace(k.remote.telegram.messages()), "or as a voice message.")
		})
		meanwhile()
		k.operate(plan(t, "Hello there, "+name, 0))
		k.remote.telegram.receive(partnerA, "hello")
		k.waitForMessage(t, "to 101: Hello there, "+name)
	}
	if got := k.collected(t); got != want+"\ntelegram Alex : It is too dark" {
		t.Errorf("feedback = %q", got)
	}
}

func TestVoiceMessagesAsFeedback(t *testing.T) {
	k := start(t)
	voice := map[string]any{"voice": map[string]any{"file_id": k.remote.addPhoto([]byte("OggS")), "mime_type": "audio/ogg"}}
	k.remote.gemini.set("", down(500))
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/feedback")
	k.remote.telegram.send(partnerA, voice)
	k.waitForMessage(t, "Please send /feedback and your message again")
	k.remote.gemini.set("", nil)
	k.remote.gemini.when(transcriptOf, `{"text":"Кнопки слишком мелкие."}`)
	k.remote.telegram.receive(partnerA, "/feedback")
	k.remote.telegram.send(partnerA, voice)
	k.waitForMessage(t, "to 101: 📝 Stored, thank you.\n“Кнопки слишком мелкие.”")
	if got := k.collected(t); got != "telegram Alex : Кнопки слишком мелкие." {
		t.Errorf("feedback = %q", got)
	}
	if !strings.Contains(k.remote.gemini.askedAbout(transcriptOf), `"mimeType":"audio/ogg"`) {
		t.Error("Gemini did not get the recording")
	}

	// So far, the model for speech was busy.
	k.remote.gemini.set("", down(500))
	delete(k.remote.gemini.broken, "speech")
	k.remote.gemini.words = "Die Schrift ist zu klein."
	k.remote.telegram.receive(partnerA, "/feedback")
	k.remote.telegram.send(partnerA, voice)
	k.waitForMessage(t, "“Die Schrift ist zu klein.”")
}

func TestScreenshotsWithFeedback(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	stored := func(count int) {
		t.Helper()
		eventually(t, fmt.Sprintf("%d stored", count), func() bool { return strings.Count(k.remote.telegram.messages(), "📝 Stored") == count })
	}
	k.photograph(t, "/feedback The buttons overlap", "one", "", "") // an album has one caption for all
	k.waitForMessage(t, "to 101: 📝 Stored, thank you. I keep only the words, not the picture.")
	k.remote.telegram.send(partnerA, map[string]any{
		"caption": "/feedback It stutters", "video": map[string]any{"file_id": "video", "mime_type": "video/mp4", "file_size": 100},
	})
	stored(2)

	k.remote.telegram.receive(partnerA, "/feedback")
	k.photograph(t, "The list is cut off", "two", "", "")
	stored(3)

	// Without a word there is nothing to store yet, and the next message still is the feedback.
	k.photograph(t, "/feedback", "", "")
	k.photograph(t, "", "", "")
	eventually(t, "two questions", func() bool { return strings.Count(k.remote.telegram.messages(), "I can keep only words") == 2 })
	k.remote.telegram.receive(partnerA, "The photo shows it")
	stored(4)

	want := "telegram Alex : The buttons overlap\ntelegram Alex : It stutters\ntelegram Alex : The list is cut off\ntelegram Alex : The photo shows it"
	if got := k.collected(t); got != want {
		t.Errorf("feedback = %q, want %q", got, want)
	}
	if n := len(k.media(t)); n != 0 {
		t.Errorf("%d pictures on the Media tab, want none", n)
	}

	// Another command ends it, and its photos are groceries again.
	k.remote.gemini.when(groceriesOf, `{"products":[`+milk+`]}`)
	k.remote.telegram.receive(partnerA, "/feedback")
	k.photograph(t, "/fridge", "", "", "")
	k.waitForMessage(t, "Frische Vollmilch")
	stored(4)
}
