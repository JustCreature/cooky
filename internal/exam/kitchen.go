package exam

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/app"
	"github.com/JustCreature/cooky/internal/config"
	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/handler"
	"github.com/JustCreature/cooky/internal/repo"
)

// The made-up household. The app calls them person1 and person2.
const (
	alex = "person1"
	kim  = "person2"
)

var names = map[string]string{alex: "Alex", kim: "Kim"}

const (
	breakfast = "breakfast"
	lunch     = "lunch"
	dinner    = "dinner"
	snack     = "snack"
)

// Every case begins on this evening, and every sentence comes a moment after the one before it.
const (
	today     = "2026-12-16"
	yesterday = "2026-12-15"
	lastWeek  = "2026-12-10"
	evening   = today + "T19:10:00+01:00"
	moment    = 20 * time.Second
)

// goods is a product as people buy it: the name is from the package, and info is what the app has found out about it.
type goods struct {
	name, info, category string
	unit                 string
	piece                float64 // grams, 0 when nobody knows
	left, pack           float64 // in the unit
	kcal, protein        float64 // per 100 g
	fat, carbs, fiber    float64
}

// fridge is what is at home when a case begins.
var fridge = []goods{
	{"Skyr Natur (Milbona)", "skyr, plain Icelandic yoghurt", "dairy", "g", 0, 450, 500, 62, 11, 0.2, 4, 0},
	{"Vollmilch 3,5 % (Weihenstephan)", "whole milk, Vollmilch, cow's milk", "dairy", "ml", 0, 800, 1000, 64, 3.3, 3.5, 4.8, 0},
	{"Hafermilch Barista", "oat milk, Hafermilch, barista oat drink", "dairy", "ml", 0, 200, 1000, 61, 1.1, 3, 7.1, 0.8},
	{"Butter", "butter", "dairy", "g", 0, 60, 250, 745, 0.7, 82, 0.6, 0},
	{"Gouda jung in Scheiben", "young Gouda slices, sliced cheese", "dairy", "g", 0, 200, 200, 350, 25, 28, 0.1, 0},
	{"Cheddar Scheiben", "cheddar slices, burger cheese", "dairy", "g", 0, 150, 150, 400, 24, 33, 1, 0},
	{"Eier Freiland Größe M", "eggs, Eier, free-range eggs", "protein", "pcs", 55, 10, 10, 154, 13, 11, 1, 0},
	{"Rinderhackfleisch", "minced beef, ground beef, Rinderhack, mince", "protein", "g", 0, 500, 500, 212, 20, 15, 0, 0},
	{"Naturtofu (Alnatura)", "tofu, plain tofu, firm tofu", "protein", "g", 0, 200, 200, 144, 15, 8.5, 1.5, 1},
	{"Falafel Bällchen", "falafel balls, chickpea balls", "protein", "g", 0, 250, 250, 250, 8, 12, 25, 6},
	{"Burger Buns Brioche", "brioche burger buns, Brötchen", "bakery", "pcs", 75, 4, 4, 280, 8, 5, 49, 2.5},
	{"Vollkornbrot", "wholemeal bread, whole grain bread", "bakery", "g", 0, 400, 500, 210, 7, 1.5, 39, 8},
	{"Zitronenkuchen", "lemon cake, lemon loaf, cake", "bakery", "g", 0, 350, 400, 400, 5, 18, 54, 1},
	{"Marmorkuchen", "marble cake, chocolate sponge cake, cake", "bakery", "g", 0, 300, 400, 410, 5.5, 20, 52, 1.5},
	{"Haferflocken zart", "rolled oats, porridge oats, Haferflocken", "pantry", "g", 0, 400, 500, 370, 13.5, 7, 59, 10},
	{"Basmati Reis", "basmati rice, rice", "pantry", "g", 0, 900, 1000, 350, 8.5, 0.8, 77, 1.5},
	{"Rote Linsen", "red lentils, lentils", "pantry", "g", 0, 500, 500, 340, 25, 1.5, 50, 11},
	{"Kokosmilch", "coconut milk", "pantry", "ml", 0, 400, 400, 180, 1.6, 18, 2.5, 0},
	{"Passierte Tomaten", "passata, tomato puree, sieved tomatoes", "pantry", "g", 0, 500, 500, 32, 1.5, 0.2, 5, 1.5},
	{"Olivenöl", "olive oil, oil", "pantry", "ml", 0, 400, 500, 820, 0, 91, 0, 0},
	{"Weizenmehl Type 405", "wheat flour, plain flour", "pantry", "g", 0, 1000, 1000, 345, 10, 1, 72, 3},
	{"Haselnusscreme", "hazelnut spread, chocolate spread, Nutella", "pantry", "g", 0, 300, 400, 540, 6, 31, 57, 3},
	{"Bananen", "bananas, banana", "produce", "pcs", 120, 3, 0, 90, 1, 0.3, 20, 2},
	{"Zwiebeln", "onions, yellow onions", "produce", "pcs", 100, 5, 0, 40, 1.1, 0.1, 8, 1.8},
	{"Orangensaft", "orange juice", "other", "ml", 0, 1000, 1000, 45, 0.7, 0.2, 10, 0.3},
	{"Pommes frites", "french fries, chips, frozen fries", "frozen", "g", 0, 750, 750, 150, 2.5, 4.5, 24, 3},

	// No case is about these. A real fridge is as full, and that makes it harder to find something.
	{"Hähnchenbrustfilet", "chicken breast, chicken fillet", "protein", "g", 0, 400, 400, 105, 23, 1.2, 0, 0},
	{"Räucherlachs in Scheiben", "smoked salmon, lox", "protein", "g", 0, 100, 200, 180, 22, 10, 0.5, 0},
	{"Thunfisch in Wasser", "tinned tuna, tuna", "protein", "g", 0, 300, 150, 108, 25, 0.8, 0, 0},
	{"Salami Milano", "salami, dry sausage", "protein", "g", 0, 80, 100, 390, 25, 32, 1, 0},
	{"Parmigiano Reggiano", "parmesan, hard cheese", "dairy", "g", 0, 150, 200, 400, 33, 30, 0, 0},
	{"Crème fraîche", "creme fraiche, sour cream", "dairy", "g", 0, 200, 200, 292, 2.4, 30, 2.5, 0},
	{"Paprika rot", "red bell peppers, peppers", "produce", "pcs", 180, 2, 0, 35, 1, 0.3, 6, 2.1},
	{"Karotten", "carrots", "produce", "g", 0, 700, 1000, 36, 0.8, 0.2, 7, 3},
	{"Champignons", "mushrooms, button mushrooms", "produce", "g", 0, 250, 250, 22, 3, 0.3, 0.6, 2},
	{"Knoblauch", "garlic", "produce", "pcs", 5, 8, 0, 142, 6, 0.1, 28, 2},
	{"Kichererbsen", "tinned chickpeas, chickpeas", "pantry", "g", 0, 530, 265, 120, 7, 2.2, 17, 6},
	{"Tomatenketchup", "ketchup", "pantry", "ml", 0, 300, 500, 100, 1.2, 0.1, 23, 1},
	{"Delikatess Mayonnaise", "mayonnaise, mayo", "pantry", "ml", 0, 150, 250, 700, 1, 77, 2, 0},
	{"Senf mittelscharf", "mustard", "pantry", "ml", 0, 180, 200, 90, 5, 4, 6, 4},
	{"Blütenhonig", "honey", "pantry", "g", 0, 350, 500, 320, 0.4, 0, 80, 0},
	{"Zartbitterschokolade 70 %", "dark chocolate", "pantry", "g", 0, 60, 100, 570, 8, 42, 36, 11},
	{"Erdnüsse geröstet", "roasted peanuts, peanuts", "pantry", "g", 0, 150, 200, 610, 26, 50, 12, 8},
	{"Fischstäbchen", "fish fingers, fish sticks", "frozen", "pcs", 30, 10, 15, 190, 13, 8, 16, 1},
}

// unbought is food of the recipes that is not at home. The app has asked for its calories long ago.
var unbought = []domain.Estimate{
	{Name: "Fresh spinach", Kcal: 23, Protein: 2.9, Fat: 0.4, Carbs: 1.4, Fiber: 2.2, Package: 250, Confidence: 90},
	{Name: "Ginger", Kcal: 80, Protein: 1.8, Fat: 0.8, Carbs: 15.8, Fiber: 2, Confidence: 85},
	{Name: "Basil pesto", Kcal: 450, Protein: 5, Fat: 45, Carbs: 6, Fiber: 2, Package: 190, Confidence: 75},
	{Name: "Spaghetti", Kcal: 355, Protein: 12.5, Fat: 1.5, Carbs: 71, Fiber: 3, Package: 500, Confidence: 90},
}

// dishes are the recipes. The names of the ingredients are in the language of the kitchen, so each one says which product it is.
var dishes = []recipe{
	{"Smash Burger with Fries", 35, []part{
		{"Minced beef", "Rinderhackfleisch", 250, "g"}, {"Burger buns", "Burger Buns Brioche", 2, "pcs"}, {"Cheddar", "Cheddar Scheiben", 40, "g"}, {"French fries", "Pommes frites", 300, "g"},
	}, []string{"Bake the fries", "Fry the patties", "Build the burgers"}, false},
	{"Overnight Oats", 10, []part{
		{"Rolled oats", "Haferflocken zart", 100, "g"}, {"Whole milk", "Vollmilch 3,5 % (Weihenstephan)", 200, "ml"}, {"Banana", "Bananen", 1, "pcs"},
	}, []string{"Mix everything", "Leave it in the fridge"}, false},
	{"Red Lentil Curry", 30, []part{
		{"Red lentils", "Rote Linsen", 200, "g"}, {"Coconut milk", "Kokosmilch", 400, "ml"}, {"Basmati rice", "Basmati Reis", 150, "g"}, {"Fresh spinach", "", 200, "g"}, {"Ginger", "", 20, "g"},
	}, []string{"Cook the rice", "Simmer the lentils", "Add the spinach"}, false},
	{"Grandma's Pancakes", 25, []part{
		{"Flour", "Weizenmehl Type 405", 200, "g"}, {"Whole milk", "Vollmilch 3,5 % (Weihenstephan)", 300, "ml"}, {"Eggs", "Eier Freiland Größe M", 2, "pcs"},
	}, []string{"Mix the batter", "Bake the pancakes"}, true},
	{"Tofu Pesto Pasta", 20, []part{ // the calories of the pesto and the pasta are estimated
		{"Tofu", "Naturtofu (Alnatura)", 200, "g"}, {"Basil pesto", "", 60, "g"}, {"Spaghetti", "", 200, "g"},
	}, []string{"Cook the pasta", "Fry the tofu", "Mix everything"}, false},
}

type recipe struct {
	title       string
	minutes     int
	ingredients []part
	steps       []string
	locked      bool
}

type part struct {
	name, product string // no product when the fridge does not know it
	amount        float64
	unit          string
}

// meals of the days before. What somebody eats again and again is a habit, which the assistant knows.
var meals = []struct {
	date, who, meal, product string
	amount                   float64
}{
	{"2026-12-12", alex, breakfast, "Skyr Natur (Milbona)", 150},
	{"2026-12-13", kim, breakfast, "Eier Freiland Größe M", 2},
	{"2026-12-14", alex, breakfast, "Skyr Natur (Milbona)", 150},
	{yesterday, alex, breakfast, "Skyr Natur (Milbona)", 150},
	{yesterday, alex, breakfast, "Bananen", 1},
	{yesterday, kim, breakfast, "Eier Freiland Größe M", 2},
	{yesterday, kim, dinner, "Gouda jung in Scheiben", 50},
}

var (
	needed = []string{"Broccoli", "Butter"}
	chores = []string{"Water the basil", "Clean the oven"}
)

// Kitchen is the real app with a database of its own. Its methods prepare a case, and the first one that fails is in err.
type Kitchen struct {
	ctx   context.Context // of the case, so that preparing one is short to write
	api   handler.Local
	db    *sql.DB
	now   time.Time
	err   error
	close func()

	chat *chat
	talk sync.Once // the bot answers from the first message on
	run  func(context.Context)
}

// open starts the app with the database in a folder. Nothing but the questions to Gemini can leave this computer: they go to one address,
// and everything else that the app wants from the internet to the other.
func open(ctx context.Context, dir, gemini, elsewhere, model string) (*Kitchen, error) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return nil, err
	}
	now, err := time.Parse(time.RFC3339, evening)
	if err != nil {
		return nil, err
	}
	// Nothing comes from the environment, where the real kitchen can have its secrets.
	cfg := config.Config{
		DataDir: dir, Zone: zone, Latitude: "52.52", Longitude: "13.405", Country: "Germany",
		GeminiURL: gemini, GeminiKey: "exam", GeminiWait: time.Hour, // google has the real key, and the limits
		WeatherURL: elsewhere, PhotosURL: elsewhere, FactsURL: elsewhere, YouTubeURL: elsewhere, YTImageURL: elsewhere,
		SpotifyAccountsURL: elsewhere, SpotifyURL: elsewhere, PublicURL: elsewhere, YTDLP: "false",
	}
	// Without a decision model, the fast ones decide, and here that is the same one.
	cfg.Gemini = config.Models{Plan: "exam", Strong: []string{model}, Spoken: []string{model}, Fast: []string{model}}
	db, err := repo.Open(ctx, cfg.DBPath())
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	k := &Kitchen{ctx: ctx, db: db, now: now, chat: newChat()}
	if cfg.TelegramURL, err = serve(ctx, k.chat); err != nil {
		stop()
		return nil, errors.Join(err, db.Close())
	}
	cfg.TelegramToken, cfg.TelegramUserIDs = "exam", chatIDs
	kitchen, err := app.New(ctx, cfg, db, http.NotFoundHandler(), func() time.Time { return k.now })
	if err != nil {
		stop()
		return nil, errors.Join(err, db.Close())
	}
	k.api.Handler, k.run = kitchen.Handler, kitchen.Chat
	k.close = func() {
		stop()
		kitchen.Hub.Close()
		_ = db.Close()
	}
	return k, nil
}

// furnish makes the kitchen with which every case begins. Each of them gets a copy of the database.
func furnish(ctx context.Context, dir, elsewhere string) error {
	k, err := open(ctx, dir, elsewhere, elsewhere, "none")
	if err != nil {
		return err
	}
	defer k.close()
	k.send("PUT", "/api/settings", with{"language": "en", "assistant_name": "Jay"})
	for person, name := range names {
		k.send("PUT", "/api/household/"+person+"/name", with{"name": name})
		k.send("PUT", "/api/household/"+person+"/goals", with{"by": "calories", "kcal": 2000})
	}
	if err := repo.NewEstimates(k.db).Learn(ctx, unbought); err != nil {
		return err
	}
	products := repo.NewProducts(k.db)
	for i, g := range fridge {
		body := with{
			"name": g.name, "category": g.category, "stock_status": "have", "default_unit": g.unit, "barcode": fmt.Sprintf("40000000%05d", i+1), "source": "off",
			"kcal_100g": g.kcal, "protein_100g": g.protein, "fat_100g": g.fat, "carbs_100g": g.carbs, "fiber_100g": g.fiber, "fiber_source": "off", "quantity": 1000,
		}
		if g.piece > 0 {
			body["grams_per_piece"] = g.piece
		}
		if g.pack > 0 {
			body["package_quantity"] = g.pack
		}
		var p domain.Product
		k.ask("POST", "/api/fridge/products", body, &p)
		if p.Info = g.info; k.err == nil {
			k.err = products.SetInfo(ctx, p, "English")
		}
	}
	for _, m := range meals {
		k.eat(m.date, m.who, m.meal, m.product, m.amount)
	}
	for _, g := range fridge { // the meals have taken something out
		k.stock(g.name, g.left)
	}
	for _, d := range dishes {
		recipe := with{"title": d.title, "servings": 2, "est_total_sec": d.minutes * 60}
		var ingredients, steps []with
		for _, i := range d.ingredients {
			ingredient := with{"name": i.name, "amount": i.amount, "unit": i.unit, "store_category": "other"}
			if i.product != "" {
				ingredient["product_id"] = k.product(i.product)
			}
			ingredients = append(ingredients, ingredient)
		}
		for _, title := range d.steps {
			steps = append(steps, with{"title": title, "text": title + ".", "est_timer_sec": 0})
		}
		recipe["ingredients"], recipe["steps"] = ingredients, steps
		var made domain.Recipe
		k.ask("POST", "/api/recipes", recipe, &made)
		k.send("PUT", fmt.Sprintf("/api/recipes/%d/lock", made.ID), with{"locked": d.locked})
	}
	for _, name := range needed {
		k.send("POST", "/api/shopping", with{"name": name})
	}
	for _, title := range chores {
		k.send("POST", "/api/home/items", with{"type": "task", "title": title})
	}
	return k.err
}

// copyOf starts the app with a copy of a kitchen, which is closed.
func copyOf(ctx context.Context, original, dir, gemini, elsewhere, model string) (*Kitchen, error) {
	raw, err := os.ReadFile(filepath.Join(original, "kitchen.db")) //nolint:gosec // we have made this folder
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "kitchen.db"), raw, 0o600); err != nil { //nolint:gosec // the same
		return nil, err
	}
	return open(ctx, dir, gemini, elsewhere, model)
}

type with map[string]any

// ask calls an endpoint of the app, and remembers the first error.
func (k *Kitchen) ask(method, path string, body, answer any) {
	if k.err != nil {
		return
	}
	var raw []byte
	if body != nil {
		if raw, k.err = json.Marshal(body); k.err != nil {
			return
		}
	}
	status, got := k.api.Call(k.ctx, method, path, raw)
	if status < 200 || status > 299 {
		k.err = fmt.Errorf("%s %s = %d %s", method, path, status, got)
	} else if answer != nil {
		k.err = json.Unmarshal(got, answer)
	}
}

func (k *Kitchen) send(method, path string, body any) { k.ask(method, path, body, nil) }

// fail says that a case needs something that is not in the kitchen.
func (k *Kitchen) fail(what, name string) {
	k.err = cmp.Or(k.err, fmt.Errorf("there is no %s %q", what, name))
}

func (k *Kitchen) product(name string) int64 {
	var all []domain.Product
	k.ask("GET", "/api/fridge/products", nil, &all)
	at := slices.IndexFunc(all, func(p domain.Product) bool { return p.Name == name })
	if at < 0 {
		k.fail("product", name)
		return 0
	}
	return all[at].ID
}

func (k *Kitchen) recipe(title string) domain.Recipe {
	var all []domain.RecipeSummary
	var recipe domain.Recipe
	k.ask("GET", "/api/recipes", nil, &all)
	at := slices.IndexFunc(all, func(r domain.RecipeSummary) bool { return r.Title == title })
	if at < 0 {
		k.fail("recipe", title)
		return recipe
	}
	k.ask("GET", fmt.Sprintf("/api/recipes/%d", all[at].ID), nil, &recipe)
	return recipe
}

// stock says how much of a product is left.
func (k *Kitchen) stock(product string, left float64) {
	k.send("PATCH", fmt.Sprintf("/api/fridge/products/%d/stock", k.product(product)), with{"quantity": left})
}

// eat logs something from the fridge.
func (k *Kitchen) eat(date, who, meal, product string, amount float64) {
	k.send("POST", "/api/macros/diary", with{"date": date, "person": who, "meal": meal, "product_id": k.product(product), "amount": amount})
}

// nougat is a chocolate bar with two sticks that both had last week.
func (k *Kitchen) nougat() {
	k.send("POST", "/api/actions/eat", with{
		"food": "Milk Nougat Bar", "date": lastWeek, "meal": snack, "person1": "2 sticks", "person2": "2 sticks",
		"values": with{"of": "2 sticks", "kcal": 245, "protein": 3.4, "fat": 15.1, "carbs": 21.5},
	})
}

// before logs what both had last week of something that is not in the fridge, with its calories.
func (k *Kitchen) before(food, meal, alexHad, kimHad, of string, kcal float64) {
	k.send("POST", "/api/actions/eat", with{
		"food": food, "date": lastWeek, "meal": meal, "person1": alexHad, "person2": kimHad, "values": with{"of": of, "kcal": kcal, "protein": kcal / 20, "fat": kcal / 20, "carbs": kcal * 7 / 80, "source": "manual"},
	})
}

// barbecue is a dinner with many things, and biscuits a breakfast with two.
func (k *Kitchen) barbecue() {
	k.before("Chicken patty", dinner, "110 g", "", "110 g", 250)
	k.before("Coleslaw", dinner, "150 g", "100 g", "100 g", 120)
	k.before("Corn on the cob", dinner, "1 pcs", "1 pcs", "1 pcs", 155)
	k.before("Iced tea", dinner, "400 ml", "300 ml", "100 ml", 28)
	k.before("Halloumi skewer", dinner, "1 pcs", "2 pcs", "1 pcs", 210)
	k.before("Garlic bread", dinner, "2 slices", "1 slice", "1 slice", 95)
}

func (k *Kitchen) biscuits() {
	k.before("Crunch & Crisp", breakfast, "80 g", "80 g", "80 g", 360)
	k.before("Kefir 2%", breakfast, "300 g", "300 g", "300 g", 150)
}

// share logs a recipe for both people, in percent.
func (k *Kitchen) share(title, meal string, alexHad, kimHad float64) {
	id := k.recipe(title).ID
	k.send("POST", "/api/macros/diary", with{"date": today, "person": alex, "meal": meal, "recipe_id": id, "percent": alexHad})
	k.send("POST", "/api/macros/diary", with{"date": today, "person": kim, "meal": meal, "recipe_id": id, "percent": kimHad})
}

// change sets the amount of an ingredient of a recipe.
func (k *Kitchen) change(title, ingredient string, amount float64) {
	recipe := k.recipe(title)
	at := slices.IndexFunc(recipe.Ingredients, func(i domain.Ingredient) bool { return i.Name == ingredient })
	if at < 0 {
		k.fail("ingredient", ingredient)
		return
	}
	k.send("PATCH", fmt.Sprintf("/api/recipes/%d", recipe.ID), with{"ingredients": []with{{"id": recipe.Ingredients[at].ID, "amount": amount}}})
}

func (k *Kitchen) timer(name string, minutes int) {
	k.send("POST", "/api/timers", with{"name": name, "seconds": minutes * 60})
}

func (k *Kitchen) stopwatch(name string) { k.send("POST", "/api/timers", with{"name": name}) }

// say tells the assistant something, as if somebody had said it in the kitchen, and returns what it answers.
func (k *Kitchen) say(sentence string) (string, error) {
	k.now = k.now.Add(moment)
	raw, err := json.Marshal(with{"text": sentence})
	if err != nil {
		return "", err
	}
	status, got := k.api.Call(k.ctx, "POST", "/api/voice", raw)
	var answer struct{ Text, Detail string }
	if err := json.Unmarshal(got, &answer); err != nil {
		return "", fmt.Errorf("the app answered %d: %s", status, got)
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("the app answered %d: %s", status, answer.Detail)
	}
	return answer.Text, nil
}

// serve answers HTTP requests on a free port of this computer until ctx ends.
func serve(ctx context.Context, h http.Handler) (address string, err error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	server := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	context.AfterFunc(ctx, func() { _ = server.Close() })
	return "http://" + listener.Addr().String(), nil
}

// theInternet is all that the app gets from other services: the weather, and no product, picture or video.
func theInternet(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/v1/forecast":
		_, _ = io.WriteString(w, `{"current":{"temperature_2m":4.2,"weather_code":3}}`)
	case strings.HasPrefix(r.URL.Path, "/api/v2/product/"):
		_, _ = io.WriteString(w, `{"status":0}`)
	default:
		http.NotFound(w, r)
	}
}
