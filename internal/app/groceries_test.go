package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	groceriesOf = "a household has just bought" // the question about photos
	nothingToDo = `{"bought_ids":[],"restock":[],"bought_extra":[],"add":[],"stock":[]}`
	tomatoes    = `{"name":"Tomaten","barcode":"","category":"produce","default_unit":"g","kcal_100g":18,"protein_100g":0.9,"fat_100g":0.2,
		"carbs_100g":3.9,"grams_per_piece":0,"basis":"estimate","confidence":82,"number":-1,"photos":[0],"alone":true}`
	milk = `{"name":"Frische Vollmilch (Weihenstephan)","barcode":"","category":"dairy","default_unit":"ml","kcal_100g":64,"protein_100g":3.4,
		"fat_100g":3.5,"carbs_100g":4.7,"grams_per_piece":0,"basis":"label","confidence":97,"number":-1,"photos":[1],"alone":true}`
)

// on makes Gemini see a product on these photos, such as "0,2". The number is the one of a barcode that is on them, or -1.
func on(product, photos string, number int) string {
	_, rest, _ := strings.Cut(product, `"number":-1,"photos":[`)
	before, _, _ := strings.Cut(product, `"number":`)
	_, rest, _ = strings.Cut(rest, "]")
	return fmt.Sprintf(`%s"number":%d,"photos":[%s]%s`, before, number, photos, rest)
}

// photograph sends photos of barcodes, or of something else when the digits are empty. The caption belongs to the first one.
// All pictures are ready before the first one is sent, because the bot waits only a moment for the rest of an album.
func (k kitchen) photograph(t *testing.T, caption, album string, codes ...string) {
	t.Helper()
	files := make([]string, len(codes))
	for i, digits := range codes {
		files[i] = k.remote.addPhoto(photo(t, digits))
	}
	for i, file := range files {
		message := map[string]any{"photo": []any{map[string]any{"file_id": "small"}, map[string]any{"file_id": file}}}
		if album != "" {
			message["media_group_id"] = album
		}
		if i == 0 && caption != "" {
			message["caption"] = caption
		}
		k.remote.telegram.send(partnerA, message)
	}
}

// stocked lists the fridge as "name kcal source confidence stock".
func (k kitchen) stocked(t *testing.T) string {
	t.Helper()
	var out []string
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		out = append(out, fmt.Sprintf("%s %.0f %s %d %s", p.Name, p.Kcal, p.Source, sure(p.Origin), p.StockStatus))
	}
	return strings.Join(out, "\n")
}

func TestGroceriesFromPhotos(t *testing.T) {
	k := start(t)
	list := k.need(t, "Miso", "Milk")
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[%d,%d],"restock":[],"bought_extra":[],"add":[],"stock":[]}`, list["Miso"], list["Milk"]))
	k.remote.gemini.when(groceriesOf, `{"products":[`+on(tomatoes, "1", -1)+`,`+on(milk, "2", -1)+`]}`)
	k.remote.gemini.pick("The purchase: Misopaste", "Miso")
	k.remote.gemini.pick("The purchase: Frische Vollmilch", "Milk")
	k.runJobs(t)

	// An album with a caption: a barcode, loose tomatoes and a nutrition table.
	k.photograph(t, "I bought everything", "42", misoCode, "", "")
	k.waitForMessage(t, "to 101: ✅ Bought: Milk, Miso\n\n🧺 In the fridge now:\n"+
		"• Miso (300 g): 198 kcal, Open Food Facts, 85% sure\n• Tomaten: 18 kcal, estimated, 82% sure\n• Milk: 64 kcal, read from the label, 95% sure\n")
	want := "Milk 64 label 95 have\nMiso 198 off 85 have\nTomaten 18 estimate 82 have" // the names of the shopping list stay
	if got := k.stocked(t); got != want {
		t.Errorf("fridge =\n%s\nwant\n%s", got, want)
	}
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		if p.Image == "" {
			t.Errorf("%s has no picture", p.Name)
		}
	}

	// More photos in the next message need no text. The database only knows the name of this product.
	k.remote.gemini.when(groceriesOf, fmt.Sprintf(`{"products":[%s]}`, strings.NewReplacer(
		`"barcode":""`, `"barcode":"`+mysteryCode+`"`, "Frische Vollmilch (Weihenstephan)", "Oat drink").Replace(on(milk, "0", 0))))
	k.photograph(t, "", "", mysteryCode)
	k.waitForMessage(t, "to 101: 🧺 In the fridge now:\n• Oat drink: 64 kcal, read from the label, 95% sure")
	if asked := k.remote.gemini.askedAbout(groceriesOf); !strings.Contains(asked, mysteryCode) || !strings.Contains(asked, "Oat drink") {
		t.Error("Gemini was not told the barcode and the name")
	}
	if drops := k.media(t); len(drops) != 0 {
		t.Errorf("groceries are on the Media tab: %+v", drops)
	}
}

func TestBarcodeAndLabelOfTheSamePackage(t *testing.T) {
	k := start(t)
	label := on(strings.Replace(milk, "Frische Vollmilch (Weihenstephan)", "Arche – Misopaste", 1), "0,1", 0)
	k.remote.gemini.when(groceriesOf, `{"products":[`+label+`]}`)
	k.runJobs(t)
	k.photograph(t, "/fridge", "3", "", misoCode)
	k.waitForMessage(t, "In the fridge now")
	k.expectLevels(t, "one package", "Misopaste (Arche) have, 300 g")
}

// Open Food Facts often knows the nutrition without the size, which is on the label.
func TestTheLabelSaysWhatTheDatabaseDoesNotKnow(t *testing.T) {
	k := start(t)
	label := on(strings.Replace(milk, `"barcode":""`, `"barcode":"","size":"1 l"`, 1), "0,1", 0)
	k.remote.gemini.when(groceriesOf, `{"products":[`+label+`]}`)
	k.runJobs(t)
	k.photograph(t, "/fridge", "3", "", sizelessCode)
	k.waitForMessage(t, "In the fridge now")
	products := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)
	if len(products) != 1 || products[0].Package == nil || *products[0].Package != 1000 || products[0].Quantity == nil || *products[0].Quantity != 1000 {
		t.Errorf("fridge = %+v, want one package of 1000", products)
	}
}

func TestAnotherBarcodeWithTheSameNameIsNotDropped(t *testing.T) {
	k := start(t)
	other := strings.NewReplacer("Frische Vollmilch (Weihenstephan)", "Arche – Misopaste", `"barcode":""`, `"barcode":"`+unknownCode+`"`).Replace(milk)
	k.remote.gemini.when(groceriesOf, `{"products":[`+on(other, "1", 1)+`]}`)
	k.runJobs(t)
	k.photograph(t, "/fridge", "3", misoCode, unknownCode)
	k.waitForMessage(t, "In the fridge now")
	if products := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil); len(products) != 2 {
		t.Errorf("fridge = %+v, want both products", products)
	}
}

func TestPhotosWithoutExplanationAreAskedAbout(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "Tomatoes! Shall I put them into the fridge?", 0))
	k.photograph(t, "", "", "", "")
	k.waitForMessage(t, "to 101: Tomatoes! Shall I put them into the fridge?")
	if got := k.stocked(t); got != "" {
		t.Errorf("fridge = %s before the answer", got)
	}
	k.remote.gemini.unplanned()
	k.remote.gemini.when(groceriesOf, `{"products":[`+tomatoes+`]}`)
	k.remote.gemini.when("Classify a message", `{"kind":"groceries","text":"","about_photos":true}`)
	k.remote.telegram.receive(partnerA, "yes")
	k.waitForMessage(t, "• Tomaten: 18 kcal")
	asked := k.remote.gemini.askedAbout("Classify a message")
	if !strings.Contains(asked, "has sent 2 photos") || !strings.Contains(asked, "user: [2 photos]") || !strings.Contains(asked, "Shall I put them into the fridge?") {
		t.Error("Gemini was not told about the photos and the question")
	}
	k.remote.telegram.receive(partnerA, "/fridge") // they are in the fridge now
	k.waitForMessage(t, "to 101: Send me photos of what you bought")
}

func TestGroceriesKeepWhatPeopleKnowBetter(t *testing.T) {
	k := start(t)
	typed := product("Tomaten", "out") // 144 kcal, typed by a person
	k.addProduct(t, typed)
	other := product("Milk", "out")
	other["barcode"], other["source"], other["confidence"] = unknownCode, "label", 90
	k.addProduct(t, other)
	k.need(t, "Paradeiser")
	impossible := strings.NewReplacer("Tomaten", "Wrong", `"kcal_100g":18`, `"kcal_100g":900`, `"fat_100g":0.2`, `"fat_100g":99`, `"carbs_100g":3.9`, `"carbs_100g":99`).Replace(tomatoes)
	misread := strings.NewReplacer("Tomaten", "Blurry", `"barcode":""`, `"barcode":"4012345678902"`).Replace(tomatoes)
	brand := strings.Replace(tomatoes, `"barcode":""`, `"barcode":"`+misoCode+`"`, 1)
	k.remote.gemini.when(groceriesOf, `{"products":[`+strings.Join([]string{tomatoes, tomatoes, impossible, misread, brand}, ",")+`]}`)
	k.remote.gemini.pick("The entry: Paradeiser", "Tomaten")
	k.remote.gemini.pick("The purchase: Misopaste", "Milk")
	k.runJobs(t)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "✅ Checked off the list: Paradeiser")
	// Another barcode is another product, and a barcode that Gemini could read is looked up.
	want := "Blurry 18 estimate 82 have\nMilk 144 label 90 out\nMisopaste (Arche) 198 off 85 have\nTomaten 144 manual 100 have\nWrong 0 shopping -1 have"
	if got := k.stocked(t); got != want {
		t.Errorf("fridge =\n%s\nwant\n%s", got, want)
	}
}

func TestGroceriesWaitWhenGeminiIsBusy(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(503))
	k.runJobs(t)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "please try again in a minute. Send /fridge to try these photos again")
	k.remote.gemini.set("", nil)
	k.remote.gemini.when(groceriesOf, `{"products":[`+tomatoes+`]}`)
	k.remote.telegram.receive(partnerA, "/fridge")
	k.waitForMessage(t, "• Tomaten: 18 kcal")

	k.remote.gemini.when(groceriesOf, `{"products":[]}`)
	k.photograph(t, "", "", "")
	k.waitForMessage(t, "I do not recognise any groceries")
}

func TestPhotosAreNotLostWhenGeminiIsBusy(t *testing.T) {
	k := start(t)
	k.operate(plan(t, "What is it?", 0))
	k.runJobs(t)
	k.photograph(t, "", "", "", "") // two photos without a text
	k.waitForMessage(t, "to 101: What is it?")
	k.remote.gemini.set("", down(503))
	k.photograph(t, "what is this?", "", "")
	k.waitForMessage(t, "please try again in a minute. Then tell me again what to do with these photos, or send /fridge for groceries")
	k.remote.gemini.unplanned()
	k.remote.gemini.set("", nil)
	k.remote.gemini.when(groceriesOf, `{"products":[`+tomatoes+`]}`)
	k.remote.telegram.receive(partnerA, "/fridge")
	k.waitForMessage(t, "• Tomaten: 18 kcal")
	if n := strings.Count(k.remote.gemini.askedAbout(groceriesOf), `"inlineData"`); n != 3 {
		t.Errorf("%d photos, want all three", n)
	}
}

func TestPhotosThatNobodyExplainsAreForgotten(t *testing.T) {
	k := start(t)
	k.operate(plan(t, "What is it?", 0), `{"calls":[],"look":true,"reply":""}`, plan(t, "Which photos?", 0))
	k.runJobs(t)
	k.photograph(t, "", "", "")
	k.waitForMessage(t, "to 101: What is it?")
	k.clock.Advance(31 * time.Minute)
	k.remote.telegram.receive(partnerA, "/fridge")
	k.waitForMessage(t, "to 101: Send me photos of what you bought")
	k.remote.telegram.receive(partnerA, "log them")
	k.waitForMessage(t, "to 101: Which photos?")
	if strings.Contains(k.remote.gemini.askedAbout(operatorQuestion), `"inlineData"`) {
		t.Error("the assistant still got the old photo")
	}
}

func TestAKnownBarcodeWithAnotherNameIsTheSameProduct(t *testing.T) {
	k := start(t)
	bought := product("Oat drink", "out")
	bought["barcode"], bought["source"] = mysteryCode, "shopping" // Open Food Facts only knew the name
	k.addProduct(t, bought)
	k.remote.gemini.when(groceriesOf, fmt.Sprintf(`{"products":[%s,%s]}`,
		strings.NewReplacer(`"barcode":""`, `"barcode":"`+mysteryCode+`"`, "Frische Vollmilch (Weihenstephan)", "Hafer Barista (Oatly)").Replace(on(milk, "1", 0)), tomatoes))
	k.runJobs(t)
	k.photograph(t, "/fridge", "5", "", mysteryCode)
	k.waitForMessage(t, "In the fridge now")
	if got := k.stocked(t); got != "Oat drink 64 label 95 have\nTomaten 18 estimate 82 have" {
		t.Errorf("fridge = %q", got)
	}
}

// upload stores a picture and returns its name.
func (k kitchen) upload(t *testing.T) string {
	t.Helper()
	return call[map[string]string](t, k, http.MethodPost, "/api/uploads", map[string]any{"photo": scene(t, 9, 1200, 900, 80)})["name"]
}

func TestAllPicturesOfAKnownProductStay(t *testing.T) {
	k := start(t)
	k.remote.gemini.pick("The purchase: Misopaste", "Miso")
	name := k.upload(t)
	miso := product("Miso", "out")
	miso["image"] = name
	k.addProduct(t, miso)
	k.runJobs(t)
	k.photograph(t, "/fridge", "", misoCode) // Open Food Facts has a picture, too
	k.waitForMessage(t, "In the fridge now")
	if p := k.known(t, "Miso"); p.Image != name || p.Photos != 3 || k.files() != 3 {
		t.Errorf("%d photos and %d files with %s in front, want also the one of the package and of Open Food Facts behind %s", p.Photos, k.files(), p.Image, name)
	}
}
