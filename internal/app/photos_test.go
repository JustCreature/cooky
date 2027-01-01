package app_test

import (
	"bytes"
	"fmt"
	"image"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	lookFirst = `{"calls":[],"final":false,"look":true,"read_messages":0,"reply":""}`
	jpegData  = `"mimeType":"image/jpeg"`
)

// seen returns the last question to the assistant, without the backslashes of JSON inside JSON.
func (k kitchen) seen() string {
	return strings.ReplaceAll(k.remote.gemini.askedAbout(operatorQuestion), `\`, "")
}

// ate is a call that logs some grams of food with 400 kcal per 100 g.
func ate(person, name string, grams int, rest string) string {
	return fmt.Sprintf(`POST /api/macros/diary {"date":"%s","person":"%s","meal":"breakfast","name":"%s","amount":%d,"per_100g":{"kcal":400,"protein":10,"fat":10,"carbs":60},"source":"label","confidence":95%s}`,
		today, person, name, grams, rest)
}

// A breakfast ended up on the Media tab, and then the bot could not see its photos.
func TestPhotosOfABreakfastGoToTheDiary(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	half := `,"percent":50`
	k.operate(plan(t, "Logged: 350 kcal of cookies and a latte for each of you.", 0,
		ate("person1", "Cookies", 175, half), ate("person2", "Cookies", 175, half),
		`POST /api/macros/diary {"date":"`+today+`","person":"person1","meal":"breakfast","name":"Latte","macros":{"kcal":200,"protein":10,"fat":8,"carbs":16},"source":"estimate","confidence":80}`))
	k.photograph(t, "Me and my wife ate this and split it 50/50, and drank a latte with 330 g of milk each", "7", "", misoCode, "")
	k.waitForMessage(t, "to 101: Logged: 350 kcal of cookies and a latte for each of you.")

	if got := k.diary(t); got != "person1 breakfast Cookies 87.5 g 350\nperson2 breakfast Cookies 87.5 g 350\nperson1 breakfast Latte  200" {
		t.Errorf("diary = %s", got)
	}
	if e := k.entries(t)[0]; e.Source != "label" || sure(e.Origin) != 95 {
		t.Errorf("source = %+v, want the label", e.Origin)
	}
	asked := k.seen()
	if n := strings.Count(asked, jpegData); n != 3 {
		t.Errorf("the assistant saw %d photos, want 3", n)
	}
	for _, want := range []string{
		`"number":1,"kind":"photo"`, "drank a latte", // what was sent
		`"number":2,"kind":"photo","at":"2026-12-25 `, `"barcode":"` + misoCode + `","product":{"name":"Misopaste (Arche)","source":"off","confidence":85,"per_100g":{"kcal":198`,
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("the assistant was not told %s", want)
		}
	}
	if drops, stock, files := k.media(t), k.stocked(t), k.files(); len(drops) != 0 || stock != "Cookies 400 label 95 out" || files != 0 {
		t.Errorf("media = %+v, fridge = %q, %d files, want only the package that they can buy again", drops, stock, files)
	}
}

// isRed reports whether a product shows the photo of its front.
func (k kitchen) isRed(t *testing.T, name string) bool {
	t.Helper()
	_, data := k.send(t, http.MethodGet, "/api/uploads/"+k.known(t, name).Image, nil)
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("picture of %s: %v", name, err)
	}
	r, g, _, _ := picture.At(20, 20).RGBA()
	return r > 0x8000 && g < 0x4000
}

func TestTheFridgeShowsTheFrontOfAPackage(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	eaten := func(image string) string {
		return ate("person1", "Biscuits", 100, `,"barcode":"`+unknownCode+`","image":`+image)
	}
	k.operate(plan(t, "Logged.", 0, strings.Replace(eaten(`1`), `"amount":100`, `"amount":0`, 1)), // refused, so its picture goes
		plan(t, "Logged.", 0, eaten(`1`), strings.Replace(eaten(`7`), "person1", "person2", 1))) // there is no seventh photo
	k.photograph(t, "We ate this", "8", front, "", unknownCode)
	k.waitForMessage(t, "to 101: Logged.")
	if !k.isRed(t, "Biscuits") {
		t.Error("the picture is not the photo that the assistant has chosen")
	}
	if n := k.files(); n != 2 || len(k.entries(t)) != 2 {
		t.Errorf("%d pictures and %d entries, want 2, with the barcode that the assistant did not mention, and 2", n, len(k.entries(t)))
	}

	// After shopping, the barcode says everything, but its side of the package is not a nice picture.
	k.remote.gemini.when(groceriesOf, `{"products":[`+on(strings.Replace(tomatoes, "Tomaten", "Crackers", 1), "2,0,9", 0)+`]}`)
	k.photograph(t, "/fridge", "9", bareCode, "", front)
	k.waitForMessage(t, "In the fridge now")
	if !k.isRed(t, "Crackers") {
		t.Error("the picture is not the front of the package")
	}
	if asked := k.remote.gemini.askedAbout(groceriesOf); !strings.Contains(strings.ReplaceAll(asked, `\`, ""), `"recognised":[{"number":0,"barcode":"`+bareCode+`","name":"Crackers"}]`) {
		t.Error("Gemini was not told which products are recognised")
	}
}

func TestTheAssistantLooksAtEarlierPhotos(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "Nice cookies!", 0), lookFirst, plan(t, "Logged the cookies.", 0, ate("person1", "Cookies", 175, "")),
		lookFirst, plan(t, "The latest ones show milk.", 0), plan(t, "Hello!", 0))
	k.photograph(t, "we ate this", "", "", "")
	k.waitForMessage(t, "to 101: Nice cookies!")
	k.remote.telegram.receive(partnerA, "You should have added that to the macros")
	k.waitForMessage(t, "to 101: Logged the cookies.")
	if got := k.diary(t); got != "person1 breakfast Cookies 175 g 700" {
		t.Errorf("diary = %s", got)
	}
	if asked := k.seen(); strings.Count(asked, jpegData) != 2 || !strings.Contains(asked, `"text":"we ate this"`) || !strings.Contains(asked, "person: [2 photos] we ate this") {
		t.Error("the assistant did not get the photos from before with their text")
	}

	// They are explained now, but the assistant can still look at them, together with new ones.
	k.photograph(t, "and what is this?", "", "")
	k.waitForMessage(t, "to 101: The latest ones show milk.")
	if asked := k.seen(); strings.Contains(asked, "Nobody has said yet what the last") {
		t.Error("photos that are in the diary still wait for an explanation")
	}
	if asked := k.seen(); strings.Count(asked, jpegData) != 3 || !strings.Contains(asked, `"number":3,"kind":"photo"`) {
		t.Error("the assistant did not get all three photos")
	}
	k.remote.telegram.receive(partnerB, "hi") // photos of the other person are nobody's business
	k.waitForMessage(t, "to 102: Hello!")
	if asked := k.seen(); strings.Contains(asked, jpegData) {
		t.Error("the assistant got photos without asking for them")
	}
}

func TestRecipesFromPhotosAndVideos(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.operate(does(t, "", "", `save_recipe {"title":"Soup","invent":"the soup on the photo","from_photos":true}`))
	k.runJobs(t)
	video := map[string]any{"file_id": "video", "mime_type": "video/mp4", "file_size": 100, "thumbnail": map[string]any{"file_id": "photo"}}
	for i, sent := range []struct{ caption, mime, wish string }{
		{"I want to cook this", "image/jpeg", "wants: Soup: the soup on the photo"},
		{"/cook the soup", "image/jpeg", "wants: the soup"},
		{"/cook the soup", "video/mp4", "wants: the soup"},
	} {
		if sent.mime == "video/mp4" {
			k.remote.telegram.send(partnerA, map[string]any{"caption": sent.caption, "video": video})
		} else {
			k.photograph(t, sent.caption, "", "")
		}
		eventually(t, "the recipe", func() bool {
			return strings.Count(k.remote.telegram.messages(), "Spicy Miso Ramen is on the kitchen screen") == i+1
		})
		if asked := k.remote.gemini.askedAbout("recipe that the attached photos or video show"); !strings.Contains(asked, sent.mime) || !strings.Contains(asked, sent.wish) {
			t.Errorf("%s: Gemini did not get the file and the wish", sent.caption)
		}
	}
	if drops := k.media(t); len(drops) != 0 || k.files() != 0 {
		t.Errorf("media = %+v with %d files", drops, k.files())
	}
	if recipe := call[domain.Recipe](t, k, http.MethodGet, "/api/recipes/3", nil); recipe.SourceType != "telegram" {
		t.Errorf("source = %q", recipe.SourceType)
	}
}

func TestAnAnsweredQuestionAboutAPhotoIsNotOpen(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "That is a quince.", 0), plan(t, "Tomatoes! Shall I put them into the fridge?", 0), plan(t, "Hello!", 0), plan(t, "Logged the tomatoes.", 0, ate("person1", "Tomatoes", 90, "")), plan(t, "Bye!", 0))
	k.photograph(t, "What is that?", "", "")
	k.waitForMessage(t, "to 101: That is a quince.")
	k.remote.telegram.receive(partnerA, "/fridge")
	k.waitForMessage(t, "to 101: Send me photos of what you bought")

	// The assistant has asked something, so the answer is about the photo.
	k.photograph(t, "Look at that", "", "")
	k.waitForMessage(t, "to 101: Tomatoes! Shall I put them into the fridge?")
	k.remote.telegram.receive(partnerA, "hi")
	k.waitForMessage(t, "to 101: Hello!")
	if asked := k.seen(); !strings.Contains(asked, "what the last 1 photos or videos before this message are for") || strings.Count(asked, jpegData) != 1 {
		t.Error("only the photo that the assistant has asked about should be open, and attached again")
	}
	k.remote.telegram.receive(partnerA, "We ate them")
	k.waitForMessage(t, "to 101: Logged the tomatoes.")
	if strings.Count(k.seen(), jpegData) != 1 {
		t.Error("the assistant had to guess what was on the photo")
	}
	k.remote.telegram.receive(partnerA, "bye")
	k.waitForMessage(t, "to 101: Bye!")
	if strings.Contains(k.seen(), jpegData) {
		t.Error("a photo that is in the diary was attached again")
	}
}

func TestAVideoIsNotInTheWayOfGroceries(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "A cooking video. Shall I write the recipe?", 0), plan(t, "What is it?", 0))
	k.remote.telegram.send(partnerA, map[string]any{"video": map[string]any{"file_id": "video", "mime_type": "video/mp4"}})
	k.waitForMessage(t, "Shall I write the recipe?")
	k.photograph(t, "", "", "", "")
	k.waitForMessage(t, "to 101: What is it?")
	k.remote.gemini.unplanned()
	k.remote.gemini.when(groceriesOf, `{"products":[`+tomatoes+`]}`)
	k.remote.telegram.receive(partnerA, "/fridge")
	k.waitForMessage(t, "• Tomaten: 18 kcal")
	if n := strings.Count(k.remote.gemini.askedAbout(groceriesOf), `"inlineData"`); n != 2 {
		t.Errorf("%d files, want the two photos", n)
	}
	k.remote.telegram.receive(partnerA, "/fridge") // only the video is left
	k.waitForMessage(t, "to 101: Send me photos of what you bought")
}

func TestCookAfterAPhotoOrVideo(t *testing.T) {
	const fromFiles = "recipe that the attached photos or video show"
	k := start(t)
	k.runJobs(t)
	for i, sent := range []struct {
		command, recipe string
		about           bool
	}{
		{"/cook", "", true},
		{"/cook make it vegetarian", `save_recipe {"title":"Curry","invent":"make it vegetarian","from_photos":true}`, true},
		{"/cook ramen", `save_recipe {"title":"Ramen","invent":"ramen"}`, false},
	} {
		k.operate(plan(t, "A cooking video. Shall I write the recipe?", 0))
		k.remote.telegram.send(partnerA, map[string]any{"video": map[string]any{"file_id": "video", "mime_type": "video/mp4"}})
		eventually(t, "the question", func() bool {
			return strings.Count(k.remote.telegram.messages(), "Shall I write the recipe?") == i+1
		})
		k.remote.gemini.unplanned()
		k.remote.gemini.set(ramenJSON(t), nil)
		if sent.recipe != "" {
			k.operate(does(t, "", "", sent.recipe))
		}
		k.remote.telegram.receive(partnerA, sent.command)
		eventually(t, "the recipe", func() bool {
			return strings.Count(k.remote.telegram.messages(), "Spicy Miso Ramen is on the kitchen screen") == i+1
		})
		_, wish, _ := strings.Cut(sent.command, " ")
		asked := k.remote.gemini.askedAbout(fromFiles)
		if used := strings.Contains(asked, "video/mp4") && strings.Contains(asked, wish); sent.about && !used || !sent.about && strings.Contains(asked, wish) {
			t.Errorf("%s: the video was used: %t, want %t", sent.command, used, sent.about)
		}
	}
}

func TestOnlyLinksGoToTheMediaTab(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "A cooking video. Shall I write the recipe?", 0))
	video := func(file map[string]any) map[string]any { return map[string]any{"video": file} }
	k.remote.telegram.send(partnerA, video(map[string]any{"file_id": "video", "mime_type": "video/mp4"}))
	k.waitForMessage(t, "to 101: A cooking video. Shall I write the recipe?")
	if asked := k.seen(); !strings.Contains(asked, `"mimeType":"video/mp4"`) || !strings.Contains(asked, `"kind":"video"`) || !strings.Contains(asked, "The message has no text") {
		t.Error("the assistant did not see the video")
	}
	k.remote.telegram.send(partnerA, video(map[string]any{"file_id": "video", "file_size": 30 << 20}))
	k.waitForMessage(t, "Telegram bots can only receive files up to 20 MB")
	k.remote.telegram.send(partnerB, video(map[string]any{"file_id": k.remote.addPhoto(make([]byte, 15<<20)), "mime_type": "video/mp4"}))
	k.waitForMessage(t, "to 102: Sorry, that did not work: invalid: this is too much to look at, I can watch videos up to 14 MB")
	k.remote.telegram.receive(partnerA, "/media")
	k.waitForMessage(t, "to 101: Only links go to the Media tab")
	k.photograph(t, "/media Our trip", "7", "", "")
	eventually(t, "one answer for the album", func() bool { return strings.Count(k.remote.telegram.messages(), "Only links go to the Media tab") == 2 })
	if drops := k.media(t); len(drops) != 0 || k.files() != 0 {
		t.Fatalf("media = %+v with %d files, want nothing without a link", drops, k.files())
	}

	k.photograph(t, "We should cook this https://youtu.be/dQw4w9WgXcQ", "", "")
	k.waitForMessage(t, "to 101: Miso Ramen · J-Kitchen is on the Media tab.")
	if drops := k.media(t); len(drops) != 1 || drops[0].Platform != "youtube" || drops[0].Caption != "We should cook this" {
		t.Errorf("media = %+v, want the link", drops)
	}
}

// curious is a plan of a model that also wants to see earlier photos and messages.
func curious(plan string) string {
	return strings.Replace(plan, `"read_messages":0`, `"look":true,"read_messages":30`, 1)
}

// There was nothing earlier, but the app threw away the finished plan and asked the same again.
func TestAPlanIsGoodWhenThereIsNothingEarlierToSee(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(curious(plan(t, "Logged: 400 kcal of cookies.", 0, ate("person1", "Cookies", 100, ""))))
	k.photograph(t, "I ate this", "7", "", "")
	k.waitForMessage(t, "to 101: Logged: 400 kcal of cookies.") // and not a second question
	if got := k.diary(t); got != "person1 breakfast Cookies 100 g 400" {
		t.Errorf("diary = %q", got)
	}
}

func TestTheAssistantHearsThatThereIsNothingEarlierToSee(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(curious(plan(t, "", 0)), plan(t, "I see cookies.", 0))
	k.photograph(t, "What is this?", "", "")
	k.waitForMessage(t, "to 101: I see cookies.")
	if asked := k.seen(); !strings.Contains(asked, "There are no earlier photos or messages") {
		t.Error("the second question does not say that there is nothing to see")
	}
}

// A model that wants to look at earlier photos often has the answer already, and there are none.
func TestAnAnswerIsNotAskedForTwice(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(`{"calls":[],"final":false,"look":true,"read_messages":0,"reply":"Eight minutes."}`, plan(t, "Asked again.", 0))
	k.remote.telegram.receive(partnerA, "How long do eggs take?")
	k.waitForMessage(t, "to 101: Eight minutes.")
}
