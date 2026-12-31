package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// table is what Gemini reads from a package: its name, unit, size and values, and where it has seen it.
type table struct {
	name, unit, size           string
	kcal, protein, fat, carbs  float64
	confidence, packages       int
	number                     int // of the recognised product
	photos, basis, loose, code string
	shared                     bool // the photo shows something else as well
}

func (l table) String() string {
	if l.confidence == 0 {
		l.confidence = 97
	}
	if l.basis == "" {
		l.basis = "label"
	}
	if l.unit == "" {
		l.unit = "g"
	}
	return fmt.Sprintf(`{"found":true,"name":%q,"barcode":%q,"category":"bakery","default_unit":%q,"size":%q,"kcal_100g":%g,"protein_100g":%g,"fat_100g":%g,"carbs_100g":%g,
		"grams_per_piece":35,"basis":%q,"confidence":%d,"number":%d,"photos":[%s],"alone":%t,"packages":%d,"loose":%q}`,
		l.name, l.code, l.unit, l.size, l.kcal, l.protein, l.fat, l.carbs, l.basis, l.confidence, l.number, l.photos, !l.shared, max(1, l.packages), l.loose)
}

// sees makes Gemini find these products on the photos of a purchase.
func (k kitchen) sees(products ...table) {
	all := make([]string, len(products))
	for i, p := range products {
		all[i] = p.String()
	}
	k.remote.gemini.when(groceriesOf, `{"products":[`+strings.Join(all, ",")+`]}`)
}

// inFridge describes products as "Wraps 298 label 98, 320 g, 8 pcs, 40 g each".
func (k kitchen) inFridge(t *testing.T) string {
	t.Helper()
	var out []string
	for _, p := range call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil) {
		out = append(out, fmt.Sprintf("%s %g %s %d, %s", p.Name, p.Kcal, p.Source, sure(p.Origin), sizes(p.ProductDraft)))
	}
	return strings.Join(out, "; ")
}

var wraps = table{name: "Weizen-Wraps (Mestemacher)", size: "320 g (8 x 40 g)", kcal: 300, protein: 8, fat: 6, carbs: 51, photos: "0"}

// "Add 2 packages" was the caption of a photo, and nobody told the part of the app that counts.
func TestTheTextSaysHowManyPackages(t *testing.T) {
	k := start(t)
	k.remote.gemini.when("Classify a message", `{"kind":"groceries","text":"","about_photos":true}`)
	k.runJobs(t)
	two := wraps
	two.packages = 2
	k.sees(two)
	k.photograph(t, "Add 2 packages", "", wrapsCode)
	k.waitForMessage(t, "• Wraps (640 g, 16 pcs): 300 kcal, read from the label, 98% sure")
	if asked := strings.ReplaceAll(k.remote.gemini.askedAbout(groceriesOf), `\`, ""); !strings.Contains(asked, `"text":"Add 2 packages"`) {
		t.Error("Gemini was not told what the person wrote")
	}

	// The next time the fridge knows everything about them, but somebody has to understand the text. This time it comes after the photo.
	k.remote.gemini.set("", nil)
	k.operate(plan(t, "Wraps. What shall I do with them?", 0))
	k.photograph(t, "look", "", wrapsCode)
	k.waitForMessage(t, "What shall I do with them?")
	k.remote.gemini.unplanned()
	k.remote.gemini.when("Classify a message", `{"kind":"groceries","text":"","about_photos":true}`)
	three := wraps
	three.packages = 3
	k.sees(three)
	k.remote.telegram.receive(partnerA, "Add 3")
	k.waitForMessage(t, "• Wraps (1.6 kg, 40 pcs)")
	if asked := strings.ReplaceAll(k.remote.gemini.askedAbout(groceriesOf), `\`, ""); !strings.Contains(asked, `"text":"Add 3"`) || !strings.Contains(asked, `"photo":0,"text":"look"`) {
		t.Error("Gemini was not told both texts")
	}
}

// The text and the photo report the same purchase, so only one of them counts.
func TestATextAndAPhotoAreOnePurchase(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	body := measured("Wraps", "g", 100, 320)
	body["barcode"] = wrapsCode
	id := k.addProduct(t, body).ID
	k.remote.gemini.when("Classify a message", `{"kind":"shopping","text":"","about_photos":true}`)
	k.remote.gemini.when("Update a household", fmt.Sprintf(`{"bought_ids":[],"restock":[{"id":%d,"quantity":"2 pack"}],
		"bought_extra":[{"name":"Cola","category":"other","quantity":"2 l"},{"name":"Plums","category":"produce","quantity":"500 g"}],"add":[],"stock":[]}`, id))
	two, cola := wraps, table{name: "Cola", unit: "ml", size: "1 l", kcal: 42, carbs: 10.6, photos: "1", number: -1, packages: 2}
	two.packages = 2
	k.sees(two, cola, table{name: "Plums", kcal: 46, protein: 0.7, fat: 0.3, carbs: 10, basis: "estimate", confidence: 85, photos: "2", number: -1}) // but not how many
	k.photograph(t, "I bought 2 packs of wraps, 2 l of cola and 500 g of plums", "1", wrapsCode, "", "")
	k.waitForMessage(t, "In the fridge now")
	k.expectLevels(t, "one purchase", "Cola have, 2 l; Plums have, 500 g; Wraps have, 740 g")
	if asked := k.remote.gemini.askedAbout(groceriesOf); strings.Count(asked, "2 packs of wraps") != 1 {
		t.Error("Gemini was told the same text twice")
	}
}

func TestAKnownPackageNeedsNoQuestion(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.sees(wraps)
	k.photograph(t, "/fridge", "", wrapsCode)
	k.waitForMessage(t, "• Wraps (320 g, 8 pcs)")
	asked := k.remote.gemini.questions()
	k.photograph(t, "/fridge", "", wrapsCode)
	k.waitForMessage(t, "• Wraps (640 g, 16 pcs)")
	if now := k.remote.gemini.questions(); now != asked {
		t.Errorf("%d more questions, want none: everything is known", now-asked)
	}
	k.expectLevels(t, "two bags", "Wraps have, 640 g")
}

// The front of a carton was read as a product of its own, because its name was not the one of Open Food Facts.
func TestTheFrontAndTheBarcodeAreOnePackage(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.sees(table{name: "Frische fettarme Milch [Gut & Günstig]", unit: "ml", size: "1 l", kcal: 64, protein: 3.4, fat: 3.5, carbs: 4.7, photos: "0,1", number: 0})
	k.photograph(t, "/fridge", "1", front, sizelessCode)
	k.waitForMessage(t, "In the fridge now")
	if got, want := k.inFridge(t), "Frische Vollmilch (Weihenstephan) 64 label 98, 1000 ml, ? pcs, ? g each"; got != want {
		t.Errorf("fridge = %s, want %s", got, want)
	}
	if !k.isRed(t, "Frische Vollmilch (Weihenstephan)") {
		t.Error("the picture is not the front")
	}
	if asked := strings.ReplaceAll(k.remote.gemini.askedAbout(groceriesOf), `\`, ""); strings.Count(asked, jpegData) != 2 ||
		!strings.Contains(asked, `"recognised":[{"number":0,"barcode":"`+sizelessCode+`","name":"Frische Vollmilch (Weihenstephan)"}]`) || !strings.Contains(asked, `"photo":1,"shows_barcode_of":0`) {
		t.Error("Gemini did not see both photos, or was not told what the barcode says")
	}

	// A model that forgets the number is no problem either: nothing else can have the barcode.
	k.sees(table{name: "Wraps XXL", size: "8 x 40 g", kcal: 300, protein: 8, fat: 6, carbs: 51, photos: "1,0", number: -1})
	k.photograph(t, "/fridge", "2", wrapsCode, front)
	k.waitForMessage(t, "• Wraps (320 g, 8 pcs)")
	// Next time there is only the front.
	k.sees(table{name: "Wraps XXL", kcal: 280, protein: 8, fat: 6, carbs: 50, photos: "0", number: -1, basis: "estimate", confidence: 70})
	k.photograph(t, "/fridge", "", front)
	k.waitForMessage(t, "• Wraps (640 g, 16 pcs): 300 kcal")
}

func TestPhotosOfTwoPackages(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	big := wraps
	big.name, big.photos = "Wraps XXL", "2" // only its front, which has no barcode
	soy := table{name: "Soy sauce", unit: "ml", size: "150 ml", kcal: 60, protein: 8, carbs: 6, photos: "1", number: 1}
	k.sees(big, soy)
	k.photograph(t, "/fridge", "1", wrapsCode, unknownCode, front)
	k.waitForMessage(t, "In the fridge now")
	k.expectLevels(t, "two packages", "Soy sauce have, 150 ml; Wraps have, 320 g")
	if got := k.known(t, "Soy sauce").Barcode; got != unknownCode {
		t.Errorf("barcode = %q, want the one on the photo, which nobody else knows", got)
	}

	// Another barcode is another product, whatever the model thinks.
	big.name, big.code, big.photos = "Wraps with corn", "4008400401621", "1"
	k.sees(big)
	k.photograph(t, "/fridge", "2", wrapsCode, "")
	k.waitForMessage(t, "• Wraps with corn (320 g, 8 pcs)")
}

func TestTheBarcodeIsEnoughWhenGeminiIsBusy(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(503))
	k.runJobs(t)
	k.photograph(t, "/fridge", "", wrapsCode)
	k.waitForMessage(t, "• Wraps (320 g): 298 kcal, Open Food Facts, 85% sure")
	k.photograph(t, "/fridge add 2", "", wrapsCode) // but nobody understands the text
	k.waitForMessage(t, "Send /fridge to try these photos again")
	k.expectLevels(t, "one bag", "Wraps have, 320 g")
}

// A box of mozzarella sticks came with a chocolate cake that nobody had bought.
func TestSomethingInventedIsAskedAbout(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	cake := table{name: "Chocolate cake", kcal: 380, protein: 5, fat: 18, carbs: 50, photos: "1", number: -1, basis: "estimate", confidence: 60, shared: true}
	sticks := wraps
	sticks.photos, sticks.shared = "0,1", true
	k.sees(sticks, cake)
	k.photograph(t, "/fridge", "1", front, wrapsCode)
	k.waitForMessage(t, "The photos seem to show Chocolate cake as well, but I am not sure, so it is not in the fridge. Did you buy it?")
	k.expectLevels(t, "one box", "Wraps have, 320 g")
	if photos := k.photosOf(t, "Wraps"); len(photos) != 2 || !k.isRed(t, "Wraps") {
		t.Errorf("photos = %+v, want both, and the front as the main one: there is no cake on it", photos)
	}

	// On a photo of its own, it is there.
	cake.photos, cake.shared = "2", false
	k.sees(sticks, cake)
	k.photograph(t, "/fridge", "2", front, wrapsCode, "")
	k.waitForMessage(t, "• Chocolate cake: 380 kcal")
	// And when a photo shows the whole purchase, one barcode says little about the rest.
	many := []table{{name: "Miso", kcal: 198, protein: 12, fat: 6, carbs: 26, photos: "0", shared: true}}
	for i := range 4 {
		many = append(many, table{name: fmt.Sprint("Thing ", i), kcal: 60, carbs: 15, photos: "0", number: -1, basis: "estimate", confidence: 60, shared: true})
	}
	k.sees(many...)
	k.photograph(t, "/fridge", "", misoCode)
	k.waitForMessage(t, "• Thing 3: 60 kcal")
}

func TestThePhotoGoesBeforeTheDatabase(t *testing.T) {
	facts := table{name: "Miso", kcal: 200, protein: 12, fat: 6, carbs: 25.5} // what Open Food Facts says, but rounded in another way
	other := table{name: "Miso", kcal: 160, protein: 10, fat: 4, carbs: 20.9}
	for name, c := range map[string]struct {
		code  string
		label table
		want  string // calories, source and confidence
	}{
		"both agree":             {misoCode, facts, "200 label 98"},
		"they differ":            {misoCode, other, "160 label 80"},
		"only the label":         {unknownCode, other, "160 label 95"},
		"only a name":            {mysteryCode, other, "160 label 95"},
		"no table on the photo":  {misoCode, table{kcal: 250, protein: 20, fat: 9, carbs: 20, basis: "estimate"}, "198 off 85"},
		"a blurred table":        {misoCode, table{kcal: 160, protein: 10, fat: 4, carbs: 20.9, confidence: 60}, "198 off 85"},
		"a digit was wrong":      {misoCode, table{kcal: 760, protein: 10, fat: 4, carbs: 20.9}, "198 off 85"},
		"wrong, and nobody else": {unknownCode, table{kcal: 760, protein: 10, fat: 4, carbs: 20.9}, "760 label 60"},
		"an estimate":            {unknownCode, table{kcal: 250, protein: 20, fat: 9, carbs: 20, basis: "estimate", confidence: 55}, "250 estimate 55"},
	} {
		t.Run(name, func(t *testing.T) {
			k := start(t)
			k.runJobs(t)
			c.label.name, c.label.photos = "Miso", "0"
			show := func(d domain.ProductDraft, o domain.Origin) string {
				return fmt.Sprintf("%g %s %d", d.Kcal, o.Source, sure(o))
			}

			k.remote.gemini.set(c.label.String(), nil) // scanned in the app
			seen := scan(t, k, c.code)
			if got := show(seen.Draft, seen.Origin); got != c.want {
				t.Errorf("app: %s, want %s", got, c.want)
			}
			k.sees(c.label) // sent to the bot
			k.photograph(t, "/fridge", "", c.code)
			k.waitForMessage(t, "In the fridge now")
			p := call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[0]
			if got := show(p.ProductDraft, p.Origin); got != c.want {
				t.Errorf("chat: %s, want %s", got, c.want)
			}
			k.photograph(t, "/fridge", "", c.code) // the same package again makes nobody more sure
			eventually(t, "the second one", func() bool { return strings.Count(k.remote.telegram.messages(), "In the fridge now") == 2 })
			p = call[[]domain.Product](t, k, http.MethodGet, "/api/fridge/products", nil)[0]
			if got := show(p.ProductDraft, p.Origin); got != c.want {
				t.Errorf("again: %s, want %s", got, c.want)
			}
			call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", p.ID), nil)
			if c.label.basis == "estimate" {
				return
			}
			code, answer := k.eatPackage(t, "Miso", c.code, true, map[string]any{ // eaten
				"per_100g":   map[string]any{"kcal": c.label.kcal, "protein": c.label.protein, "fat": c.label.fat, "carbs": c.label.carbs},
				"confidence": max(c.label.confidence, 0) + map[bool]int{true: 97}[c.label.confidence == 0],
			})
			if code != http.StatusCreated {
				t.Fatalf("eaten = %d %s", code, answer)
			}
			p = k.known(t, "Miso")
			if got := show(p.ProductDraft, p.Origin); got != c.want {
				t.Errorf("eaten: %s, want %s", got, c.want)
			}
		})
	}
}

func TestWhatPeopleHaveTypedStays(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	typed := counted("Our wraps", 320, 0, 0)
	typed["barcode"] = wrapsCode
	k.addProduct(t, typed)
	old := product("Miso", "low") // from the database, before anybody read the label
	old["barcode"], old["source"], old["kcal_100g"], old["protein_100g"], old["fat_100g"], old["carbs_100g"] = misoCode, "off", 198, 12, 6, 26
	k.addProduct(t, old)
	k.sees(wraps, table{name: "Miso", kcal: 160, protein: 10, fat: 4, carbs: 20.9, photos: "1", number: 1, size: "300 g"})
	k.photograph(t, "/fridge", "1", wrapsCode, misoCode)
	k.waitForMessage(t, "In the fridge now")
	if got, want := k.inFridge(t), "Miso 160 label 80, 300 g, ? pcs, ? g each; Our wraps 200 manual 100, 320 g, 8 pcs, 40 g each"; got != want {
		t.Errorf("fridge = %s, want %s", got, want)
	}
}

func TestImpossiblePackagesAreRefused(t *testing.T) {
	k := start(t)
	juice := table{name: "Juice", unit: "ml", size: "1 l", kcal: 45, protein: 0.5, carbs: 10}
	k.remote.gemini.set(juice.String(), nil)
	if d := scan(t, k, "").Draft; sizes(d) != "1000 ml, ? pcs, ? g each" || d.Quantity == nil || *d.Quantity != 1000 {
		t.Errorf("1 l = %s", sizes(d))
	}
	juice.size = "1 ml"
	k.remote.gemini.set(juice.String(), nil)
	if d := scan(t, k, "").Draft; d.Package != nil || d.Quantity != nil {
		t.Errorf("1 ml = %s, want that nobody knows it", sizes(d))
	}
	body := measured("Juice", "ml", 100, 1)
	if code, answer := k.send(t, http.MethodPost, "/api/fridge/products", body); code != 422 || !strings.Contains(string(answer), "a package of 1 ml is too small") {
		t.Errorf("typed = %d %s", code, answer)
	}
}

func TestTheChatAsksHowManyPiecesThereAre(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	buns := table{name: "Burger Buns", unit: "pcs", size: "300 g", kcal: 280, protein: 9, fat: 5, carbs: 48, photos: "0", number: -1}
	k.sees(buns, table{name: "Milk", unit: "ml", size: "1 l", kcal: 64, protein: 3.4, fat: 3.5, carbs: 4.7, photos: "1", number: -1})
	k.photograph(t, "/fridge", "1", "", "")
	k.waitForMessage(t, "How many pieces are in a package of Burger Buns?")
	if messages := k.remote.telegram.messages(); strings.Contains(messages, "of Milk?") || !strings.HasSuffix(messages, "of Burger Buns?") {
		t.Errorf("messages = %s, want one question at the end, and none about milk", messages)
	}
	id := k.known(t, "Burger Buns").ID
	k.operate(plan(t, "Six, so one weighs 50 g.", 0, fmt.Sprintf(`PATCH /api/fridge/products/%d {"pieces_per_package":6}`, id)))
	k.remote.telegram.receive(partnerA, "6")
	k.waitForMessage(t, "to 101: Six, so one weighs 50 g.")
	if !strings.Contains(k.seen(), "How many pieces are in a package of Burger Buns?") {
		t.Error("the assistant does not know the question")
	}
	if got := sizes(k.known(t, "Burger Buns").ProductDraft); got != "300 g, 6 pcs, 50 g each" {
		t.Errorf("buns = %s", got)
	}
	k.sees(buns)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "• Burger Buns (600 g, 12 pcs)")
	if n := strings.Count(k.remote.telegram.messages(), "How many pieces"); n != 1 {
		t.Errorf("asked %d times, want once", n)
	}
}

// "Add 2 packages" with a photo of the front of a milk carton: the size is not on it, and the 2 must not get lost without a word.
func TestTheChatAsksHowMuchIsInAPackage(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	milk := table{name: "Milk", unit: "ml", kcal: 47, protein: 3.4, fat: 1.5, carbs: 4.8, photos: "0", number: -1, packages: 2}
	k.sees(milk)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "You bought 2 packages of Milk. How much is in one?")
	k.operate(plan(t, "Two litres of milk, then.", 0, fmt.Sprintf(`PATCH /api/fridge/products/%d {"package_quantity":1000,"quantity":2000}`, k.known(t, "Milk").ID)))
	k.remote.telegram.receive(partnerA, "1 liter")
	k.waitForMessage(t, "to 101: Two litres of milk, then.")
	if k.remote.gemini.askedAbout("Classify a message") != "" {
		t.Error("the answer to our question was sorted like any message, and that made a shopping list of it")
	}
	milk.packages = 1
	k.sees(milk)
	k.photograph(t, "/fridge", "", "")
	k.waitForMessage(t, "In the fridge now")
	if n := strings.Count(k.remote.telegram.messages(), "How much is in one?"); n != 1 {
		t.Errorf("asked %d times, want only for several packages", n)
	}
}

func TestTheAppKnowsWhatToAsk(t *testing.T) {
	k := start(t)
	buns := table{name: "Burger Buns", unit: "pcs", size: "300 g", kcal: 280, protein: 9, fat: 5, carbs: 48}
	k.remote.gemini.set(buns.String(), nil)
	if seen := scan(t, k, unknownCode); !seen.AskPieces || seen.Draft.DefaultUnit != "g" {
		t.Errorf("buns = %+v, want a question about the pieces", seen)
	}
	buns.size = "6 pcs, 300 g"
	k.remote.gemini.set(buns.String(), nil)
	if seen := scan(t, k, unknownCode); seen.AskPieces || sizes(seen.Draft) != "6 pcs, 6 pcs, 50 g each" {
		t.Errorf("six buns = %+v", seen)
	}
	k.remote.gemini.set(wraps.String(), nil)
	bag := scan(t, k, wrapsCode)
	if bag.AskPieces || sizes(bag.Draft) != "320 g, 8 pcs, 40 g each" || bag.Source != "label" || *bag.Draft.Quantity != 320 {
		t.Errorf("wraps = %+v", bag)
	}
	k.remote.gemini.set("", down(503)) // then the barcode is enough
	if bag = scan(t, k, wrapsCode); bag.Source != "off" || sure(bag.Origin) != 85 || sizes(bag.Draft) != "320 g, ? pcs, ? g each" {
		t.Errorf("without Gemini = %+v", bag)
	}
}

// The assistant renamed a product, and then set a quantity. Both times the barcode, the picture and the size of the package were gone.
func TestACorrectionKeepsEverythingElse(t *testing.T) {
	k := start(t)
	body := counted("Patties", 400, 4, 0)
	body["barcode"], body["image"], body["source"], body["confidence"] = misoCode, k.upload(t), "label", 95
	path := fmt.Sprintf("/api/fridge/products/%d", k.addProduct(t, body).ID)
	change := func(change map[string]any) domain.Product {
		t.Helper()
		return call[domain.Product](t, k, http.MethodPatch, path, change)
	}
	complete := func(when, want string, p domain.Product) {
		t.Helper()
		if got := fmt.Sprintf("%s %g %s %d, %s, %s", p.Name, p.Kcal, p.Source, sure(p.Origin), p.Level(), sizes(p.ProductDraft)); got != want || p.Barcode != misoCode || p.Image != body["image"] {
			t.Errorf("%s: %s with barcode %q and picture %q, want %s", when, got, p.Barcode, p.Image, want)
		}
	}
	complete("another name", "Chicken Patties 200 label 95, have, 400 g, 400 g, 4 pcs, 100 g each", change(map[string]any{"name": "Chicken Patties"}))
	complete("another quantity", "Chicken Patties 200 label 95, have, 200 g, 400 g, 4 pcs, 100 g each", change(map[string]any{"quantity": 200}))
	complete("the same values", "Chicken Patties 200 label 95, have, 200 g, 400 g, 4 pcs, 100 g each", change(map[string]any{"kcal_100g": 200}))
	complete("other pieces", "Chicken Patties 200 label 95, have, 200 g, 400 g, 5 pcs, 80 g each", change(map[string]any{"pieces_per_package": 5}))
	complete("counted", "Chicken Patties 200 label 95, have, 2.5 pcs, 5 pcs, 5 pcs, 80 g each", change(map[string]any{"default_unit": "pcs"}))
	complete("out", "Chicken Patties 200 label 95, out, 5 pcs, 5 pcs, 80 g each", change(map[string]any{"stock_status": "out"}))
	complete("other values", "Chicken Patties 210 manual 100, out, 5 pcs, 5 pcs, 80 g each", change(map[string]any{"kcal_100g": 210}))
	complete("read from a photo", "Chicken Patties 203 label 90, out, 5 pcs, 5 pcs, 80 g each", change(map[string]any{"kcal_100g": 203, "source": "label", "confidence": 90}))

	call[domain.Product](t, k, http.MethodPatch, path, map[string]any{"kcal_100g": 200, "source": "off", "confidence": 100})
	if _, err := k.conn.ExecContext(t.Context(), "UPDATE fridge_products SET confidence = 95"); err != nil { // the database was trusted more once
		t.Fatal(err)
	}
	complete("an old rating", "Patties 200 off 95, out, 5 pcs, 5 pcs, 80 g each", change(map[string]any{"name": "Patties"}))

	k.addProduct(t, product("Buns", "have"))
	for name, tc := range map[string]struct {
		change map[string]any
		code   int
	}{
		"the name is empty":   {map[string]any{"name": " "}, 422},
		"nobody is sure":      {map[string]any{"kcal_100g": 100, "source": "estimate"}, 422},
		"more than 100 g":     {map[string]any{"protein_100g": 90}, 422},
		"tiny":                {map[string]any{"default_unit": "g", "package_quantity": 1}, 422},
		"a field that is not": {map[string]any{"calories": 1}, 422},
	} {
		if code, answer := k.send(t, http.MethodPatch, path, tc.change); code != tc.code {
			t.Errorf("%s = %d %s, want %d", name, code, answer, tc.code)
		}
	}
	buns := fmt.Sprintf("/api/fridge/products/%d", k.known(t, "Buns").ID)
	if code, answer := k.send(t, http.MethodPatch, buns, map[string]any{"default_unit": "pcs"}); code != 422 || !strings.Contains(string(answer), "what one piece of Buns weighs") {
		t.Errorf("counted without a weight = %d %s", code, answer)
	}
	if code, _ := k.send(t, http.MethodPatch, "/api/fridge/products/99", map[string]any{"name": "Nothing"}); code != 404 {
		t.Errorf("unknown product = %d, want 404", code)
	}
}

// A new unit came with what a piece weighs, or with how many there are, but the app converted with the old weight, or refused it without one.
func TestANewUnitIsConvertedWithTheNewWeight(t *testing.T) {
	k := start(t)
	for name, c := range map[string]struct {
		size, pieces, weight float64
		change               []map[string]any // one after the other
		want                 string
	}{
		"the pieces of a package": {300, 0, 0, []map[string]any{{"default_unit": "pcs", "pieces_per_package": 6}}, "have, 6 pcs; 6 pcs, 6 pcs, 50 g each"},
		"a package holds them":    {300, 0, 0, []map[string]any{{"default_unit": "pcs", "package_quantity": 6}}, "have, 6 pcs; 6 pcs, 6 pcs, 50 g each"},
		"another weight":          {400, 10, 40, []map[string]any{{"default_unit": "pcs", "grams_per_piece": 50}}, "have, 8 pcs; 8 pcs, 8 pcs, 50 g each"},
		"only the weight":         {300, 0, 0, []map[string]any{{"default_unit": "pcs", "grams_per_piece": 75}}, "have, 4 pcs; 4 pcs, 4 pcs, 75 g each"},
		"both":                    {400, 10, 40, []map[string]any{{"default_unit": "pcs", "pieces_per_package": 4, "grams_per_piece": 50}}, "have, 8 pcs; 4 pcs, 4 pcs, 50 g each"},
		"weighed again": {
			400, 10, 40,
			[]map[string]any{{"default_unit": "pcs"}, {"default_unit": "g", "grams_per_piece": 50}},
			"have, 500 g; 500 g, 10 pcs, 50 g each",
		},
		"weighed as a package": {
			400, 10, 40,
			[]map[string]any{{"default_unit": "pcs"}, {"default_unit": "g", "package_quantity": 500}},
			"have, 500 g; 500 g, 10 pcs, 50 g each",
		},
	} {
		path := fmt.Sprintf("/api/fridge/products/%d", k.addProduct(t, counted(name, c.size, c.pieces, c.weight)).ID)
		var now domain.Product
		for _, change := range c.change {
			now = call[domain.Product](t, k, http.MethodPatch, path, change)
		}
		if got := now.Level() + "; " + sizes(now.ProductDraft); got != c.want {
			t.Errorf("%s = %s, want %s", name, got, c.want)
		}
	}
}

func TestTheAssistantCannotReplaceAProduct(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	tofu := k.addProduct(t, measured("Tofu", "g", 200, 400))
	k.operate(plan(t, "", 0, fmt.Sprintf(`PUT /api/fridge/products/%d {"name":"Smoked tofu"}`, tofu.ID)),
		plan(t, "It is smoked tofu now.", 0, fmt.Sprintf(`PATCH /api/fridge/products/%d {"name":"Smoked tofu"}`, tofu.ID)))
	k.remote.telegram.receive(partnerA, "the tofu is smoked")
	k.waitForMessage(t, "to 101: It is smoked tofu now.")
	if asked := k.seen(); !strings.Contains(asked, "there is no such endpoint") || strings.Contains(asked, "PUT /api/fridge/products/{id}") || !strings.Contains(asked, "PATCH /api/fridge/products/{id}:") {
		t.Error("the assistant can still replace a product")
	}
	if p := k.known(t, "Smoked tofu"); p.Package == nil || *p.Package != 400 {
		t.Errorf("tofu = %+v, want its package", p)
	}
}
