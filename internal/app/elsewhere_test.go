package app_test

import (
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A chocolate bar took six tries: the voice could not find it, nobody could look up when they had it before, and its fat was that of 100 g.
func TestFoodThatTheyHadBefore(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.remote.gemini.eats("Nougat Bar", 570, 8, 36, 52, 2, 43)
	k.remote.gemini.eats("Nougat Bar, 1 sticks", 570, 8, 36, 52, 2, 21.5)
	k.remote.gemini.eats("Brisket", 250, 20, 18, 2)
	call[any](t, k, http.MethodPost, "/api/macros/diary", map[string]any{
		"date": "2026-12-20", "person": "person1", "meal": "snack", "name": "Nougat Bar", "macros": map[string]any{"kcal": 245, "protein": 3.4, "fat": 15.1, "carbs": 21.5},
	})
	values := func(food, amount string, values map[string]any) map[string]any {
		body := ate2(food, "snack", amount, "")
		body["values"] = values
		return body
	}
	k.steps(t, []step{
		{"look_up", map[string]any{"what": "eaten", "name": "nougat sticks"}, "What they had, the newest first. copy_eaten logs one of these once more:\n2026-12-20 | snack | Alex | Nougat Bar | nobody has said how much | 245 kcal 3.4 P 15.1 F 21.5 C"},
		{"look_up", map[string]any{"what": "eaten", "name": "caviar"}, "404"},
		{"eat", ate2("Nougat Bar", "snack", "4 sticks", ""), "Logged as a snack: Nougat Bar, 4 sticks for Alex, 490 kcal."}, // nobody has said how much it was on that day
		{"eat", values("Truffle", "4 pcs", map[string]any{"of": "2 pcs", "kcal": 245, "protein": 8, "fat": 37, "carbs": 53}), "Logged as a snack: Truffle, 4 pcs for Alex, 490 kcal."},
		{"eat", values("Roast", "40%", map[string]any{"of": "1 pcs", "kcal": 2000, "protein": 200, "fat": 130, "carbs": 5}), "Logged as a snack: Roast, 40% for Alex, 800 kcal."},
	})
	for _, e := range k.entries(t) {
		if e.Name == "Truffle" && (math.Round(e.Fat) != 31 || math.Round(e.Carbs) != 45 || math.Round(e.Protein) != 7) {
			t.Errorf("the truffles have the fat of another amount: %+v", e.Macros)
		}
	}

	k.clock.Advance(24 * time.Hour)
	k.remote.gemini.set("", down(503)) // nobody has to ask it
	k.steps(t, []step{
		{"eat", ate2("Nougat Bar", "snack", "2 sticks", "1 stick"), "Logged as a snack: Nougat Bar, 2 sticks for Alex, 245 kcal, and 1 stick for Kim, 123 kcal."},
		{"eat", ate2("Nougat Bar", "dinner", "3 pcs", ""), "Logged for dinner: Nougat Bar, 3 pcs for Alex, 368 kcal."}, // the sticks, in the words of a model
		{"eat", ate2("truffle", "snack", "1 truffle", "50 g"), "503"},                                                  // pieces say nothing about grams
		{"eat", ate2("truffle", "snack", "1 truffle", ""), "Logged as a snack: Truffle, 1 truffle for Alex, 122 kcal."},
		{"eat", ate2("roast", "dinner", "", "20%"), "Logged for dinner: Roast, 20% for Kim, 400 kcal."},
	})

	k.remote.gemini.set("", nil)
	k.operate(does(t, "", "", `look_up {"what":"eaten","name":"Nougat sticks"}`), plan(t, "On 20 December, with 245 kcal.", 0))
	k.remote.telegram.receive(partnerA, "When did we have that nougat?")
	k.waitForMessage(t, "to 101: On 20 December, with 245 kcal.")
	asked := k.seen()
	for _, want := range []string{"- Nougat Bar, the last time", "- Truffle, the last time 1 truffle", "2026-12-20 | snack | Alex | Nougat Bar | nobody has said how much | 245 kcal"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the assistant does not know %q", want)
		}
	}
}

// "I can't find that item", and it had not asked the app.
func TestTheModelSaysThatSomethingIsNotThere(t *testing.T) {
	k := start(t)
	call[any](t, k, http.MethodPost, "/api/macros/diary", map[string]any{
		"date": today, "person": "person1", "meal": "lunch", "name": "Nougat Bar", "macros": map[string]any{"kcal": 245, "protein": 3, "fat": 15, "carbs": 21},
	})
	k.remote.gemini.when(operatorQuestion, does(t, "", "", `eat {"food":"Nougat Bar","meal":"snack","person1":"2 pcs","values":{"of":"1 pcs","kcal":120,"protein":2,"fat":7,"carbs":11}}`))
	k.remote.live = talker(t, func(gemini *geminiLine) {
		gemini.send(heard("Add two nougat bars for me."), said("I can't find that item in the kitchen."), finished)
		if urged := gemini.hear("realtimeInput"); !strings.Contains(urged, "nothing has happened") || !strings.Contains(urged, "two nougat bars") {
			t.Errorf("urged = %s", urged)
		}
		gemini.send(`{"toolCall":{"functionCalls":[{"id":"1","name":"kitchen","args":{"kind":"app","text":"Add two nougat bars for me"}}]}}`)
		gemini.hear("toolResponse")
		gemini.send(said("I could not find more about it."), finished, goodbye) // after a call, that can be true
	})
	conn, _ := k.converse(t, false, k.URL)
	happenings(t, conn)
	if all := k.entries(t); len(all) != 2 || all[1].Kcal != 240 || all[1].Meal != "snack" {
		t.Errorf("diary = %+v", all)
	}
}
