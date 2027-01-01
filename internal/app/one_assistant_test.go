package app_test

import (
	"strings"
	"testing"
)

// A small model sorted the messages, and "add 40% of this brisket to the dinner" was a wish for a recipe. Nobody had any calories then.
func TestFoodFromAPhotoIsLoggedForYesterday(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.operate(
		plan(t, "A brisket with potatoes. What shall I do with it?", 0),
		`{"actions":[],"look":true,"reply":"","rest":""}`,
		does(t, "", "", `eat {"food":"Brisket","meal":"dinner","date":"2026-12-24","person1":"40%","person2":"20%","again":false,"values":{"of":"all of it","kcal":2700,"protein":240,"fat":170,"carbs":58}}`),
	)
	k.photograph(t, "", "5", "", "")
	k.waitForMessage(t, "What shall I do with it?")
	k.remote.telegram.receive(partnerA, "Add 40% of this brisket to me and 20% to Kim for the dinner of yesterday")
	k.waitForMessage(t, "to 101: Logged for dinner yesterday: Brisket, 40% for Alex, 1080 kcal, and 20% for Kim, 540 kcal.")
	if asked := k.seen(); strings.Count(asked, jpegData) != 2 {
		t.Error("the assistant did not get the photos of the brisket")
	}
	if recipes := k.remote.gemini.askedAbout("Write one complete recipe"); recipes != "" {
		t.Error("somebody has written a recipe")
	}
}

func TestVoiceMessagesInTheChat(t *testing.T) {
	k := atHome(t)
	k.runJobs(t)
	k.remote.gemini.words = "I had a hundred grams of skyr for lunch"
	k.operate(does(t, "", "", `eat {"food":"skyr","meal":"lunch","person2":"100 g"}`), plan(t, "Yes, you had skyr.", 0))
	k.remote.telegram.send(partnerB, map[string]any{"voice": map[string]any{"file_id": "voice", "mime_type": "audio/ogg"}})
	k.waitForMessage(t, "to 102: “I had a hundred grams of skyr for lunch”\n\nLogged for lunch: Skyr Natur (Milbona), 100 g for Kim, 144 kcal.")
	if asked := k.seen(); !strings.Contains(asked, "A machine has heard the words") || strings.Contains(asked, "is read aloud") {
		t.Error("the assistant does not know that somebody has said this, and reads the answer")
	}
	k.remote.telegram.receive(partnerB, "Was that right?")
	k.waitForMessage(t, "to 102: Yes, you had skyr.")
	if !strings.Contains(k.seen(), "person: [a voice message] I had a hundred grams of skyr for lunch") {
		t.Error("the conversation does not have the words")
	}
	if got := k.timeline(t); !strings.Contains(got, "“[a voice message]”\n18:42:00    ") || !strings.Contains(got, "heard “I had a hundred grams of skyr for lunch”") {
		t.Errorf("the journal does not have the words:\n%s", got)
	}
	k.remote.gemini.set("", down(503))
	k.remote.telegram.send(partnerB, map[string]any{"voice": map[string]any{"file_id": "voice", "mime_type": "audio/ogg"}})
	k.waitForMessage(t, "Please say it again, or write it")
}

func TestARecipeForTheChatCanBePlanned(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.operate(does(t, "", "Enjoy!", `save_recipe {"title":"Ramen","invent":"something with noodles for Friday","plan":true}`), does(t, "", "", "show_list {}"))
	k.remote.telegram.receive(partnerA, "Let us cook something with noodles on Friday")
	k.waitForMessage(t, "to 101: Writing the recipe, this can take a minute…")
	k.waitForMessage(t, "to 101: Spicy Miso Ramen is on the kitchen screen (2 servings, about 25 min).\n\nIt is planned. On the shopping list:\n• ")
	k.waitForMessage(t, "Enjoy!")
	k.remote.telegram.receive(partnerA, "What do we need?")
	k.waitForMessage(t, "to 101: Shopping list:\n\nFor Spicy Miso Ramen:\n• ")
	if source := k.saved(t, 1).SourceType; source != "telegram" {
		t.Errorf("source = %s", source)
	}
}

// The assistant could not write a recipe from photos that nobody has sent.
func TestThereAreNoPhotosForTheRecipe(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(does(t, "", "", `save_recipe {"title":"Soup","invent":"this soup","from_photos":true}`))
	k.remote.telegram.receive(partnerA, "I want to cook this soup")
	k.waitForMessage(t, "to 101: Sorry, that did not work: invalid: there are no photos to write a recipe from")
}
