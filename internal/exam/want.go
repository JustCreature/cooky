package exam

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// Case is something that people say, and what they want to have afterwards.
type Case struct {
	Name   string
	Before func(*Kitchen) // what is different from the kitchen that every case begins with
	Talk   []Turn
	Want   Want
}

// Turn is one sentence.
type Turn struct {
	Say     string
	Write   bool     // in the chat, and not said in the kitchen
	Photos  []string // with it, by their names in chat.go
	Asks    bool     // the right answer is a question, and until somebody has answered it, nothing changes
	IfAsked bool     // only said when the answer before was a question
}

func say(sentence string) Turn    { return Turn{Say: sentence} }
func unsure(sentence string) Turn { return Turn{Say: sentence, Asks: true} }

// text is a sentence with its photos, for the results.
func (t Turn) text() string {
	if len(t.Photos) == 0 {
		return t.Say
	}
	return strings.TrimSpace("[photos: " + strings.Join(t.Photos, ", ") + "] " + t.Say)
}

// write is a message of Alex in Telegram, with photos or without them.
func write(text string, photos ...string) Turn { return Turn{Say: text, Write: true, Photos: photos} }

// ifAsked is the answer to a question that is allowed, but not needed.
func ifAsked(sentence string) Turn { return Turn{Say: sentence, IfAsked: true} }

// Want is what the app shows in the end. A list has everything that is in its area then, not only what is new. An area that is missing here
// has to stay as it was, and so has the rest of the app. An empty list means that nothing is left.
type Want struct {
	Diary    []Ate            // of today. All other days stay as they are
	Past     map[string][]Ate // what is new on other days
	Fridge   []Stock          // only the products that change. All others stay as they are
	New      []string         // products that were not in the fridge before
	Recipes  []Dish           // only the recipes that change. All others stay as they are
	List     []string
	Timers   []Clock
	Waiting  []string // those of them that somebody has to start
	Tasks    []string
	Feedback []string
	Messages []string // to the other person, in Telegram
	Free     []string // areas that may change or not

	// About the last answer. Only what matters, never how it is worded.
	Says    []string // each of them, or one of several words with "|" between them
	Number  Range    // this number is in it
	Numbers bool     // the calories in it are those that the app shows
}

// Ate is what one person has eaten in one meal, no matter in how many entries. What is part of the name in the diary.
type Ate struct {
	Who, Meal, What string
	Kcal            Range
}

// Stock is a product that has changed. The app must not lose or change anything else about it, but it may learn something new.
type Stock struct {
	What string
	Left float64 // in the unit of the product
	Kcal float64 // per 100 g, when that has changed as well
}

// Dish is a recipe that is new or has changed.
type Dish struct {
	Was     string            // its title before. Empty for a new one
	Title   string            // part of the title now. Empty when it was deleted
	With    map[string]string // ingredients with their amounts: all of a new recipe, or those that are different now
	Kcal    Range             // of a new recipe: then its ingredients are the right products of the fridge
	Planned bool
}

const gone = "gone" // as the amount of an ingredient that a recipe has lost

// Clock is a timer with the minutes that are left. It runs, unless its name is in Waiting.
type Clock struct {
	Name    string
	Minutes float64
}

// Range is from the least to the most that is right.
type Range struct{ Min, Max float64 }

func (r Range) has(v float64) bool { return v >= r.Min && v <= r.Max }

func (r Range) String() string {
	if r.Max-r.Min <= max(4, 0.05*r.Max) {
		return fmt.Sprintf("%.0f", (r.Min+r.Max)/2)
	}
	return fmt.Sprintf("%.0f to %.0f", r.Min, r.Max)
}

// between is for estimates.
func between(least, most float64) Range { return Range{least, most} }

// about is for what the app calculates. Only rounding makes a difference.
func about(v float64) Range { return Range{v - max(1.5, 0.015*v), v + max(1.5, 0.015*v)} }

// of returns the calories of an amount of a product, in its unit.
func of(product string, amount float64) Range { return about(kcalOf(product, amount)) }

func kcalOf(product string, amount float64) float64 {
	at := slices.IndexFunc(fridge, func(g goods) bool { return g.name == product })
	if at < 0 {
		panic("no such product in the fridge: " + product) // found by the tests
	}
	return fridge[at].kcal * amount * cmp.Or(fridge[at].piece, 1) / 100
}

// portion returns the calories of a part of a recipe, in percent.
func portion(title string, percent float64) Range {
	at := slices.IndexFunc(dishes, func(d recipe) bool { return d.title == title })
	if at < 0 {
		panic("no such recipe: " + title)
	}
	var sum float64
	for _, i := range dishes[at].ingredients {
		if i.product != "" {
			sum += kcalOf(i.product, i.amount)
		} else if at := slices.IndexFunc(unbought, func(e domain.Estimate) bool { return e.Name == i.name }); at >= 0 {
			sum += unbought[at].Kcal * i.amount / 100
		}
	}
	return about(sum * percent / 100)
}

// matches reports whether a text has one of the words of a pattern such as "beer|bier".
func matches(text, pattern string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(strings.Split(strings.ToLower(pattern), "|"), func(word string) bool { return strings.Contains(text, word) })
}

// judge compares what the app shows with what people want, and returns what is wrong.
func (w Want) judge(before, now State, reply string) []string {
	var wrong []string
	report := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	free := func(area string) bool { return slices.Contains(w.Free, area) }
	for area, judge := range map[string]func(State, State, func(string, ...any)){
		inDiary: w.diary, inFridge: w.fridge, inRecipes: w.recipes, inList: w.list, inTimers: w.timers, inTasks: w.tasks, inFeedback: w.feedback, inMessages: w.messages,
	} {
		if !free(area) {
			judge(before, now, report)
		}
	}
	unchanged(inRest, before, now, report)
	for _, words := range w.Says {
		if !matches(reply, words) {
			report("the answer does not mention %s", words)
		}
	}
	if w.Number != (Range{}) && !slices.ContainsFunc(numbers(reply, false), w.Number.has) {
		report("the answer does not have the number %s", w.Number)
	}
	if w.Numbers {
		shown := now.calories()
		for _, n := range numbers(reply, true) {
			if !slices.ContainsFunc(shown, func(v float64) bool { return about(v).has(n) }) {
				report("the answer says %.0f kcal, which is nowhere in the app", n)
			}
		}
	}
	slices.Sort(wrong) // the areas have no order
	return wrong
}

// unchanged reports everything that is different in an area.
func unchanged(area string, before, now State, report func(string, ...any)) {
	for _, line := range before.changes(area, now) {
		report("%s changed: %s", area, line)
	}
}

func (w Want) diary(before, now State, report func(string, ...any)) {
	if w.Diary == nil && w.Past == nil {
		unchanged(inDiary, before, now, report)
		return
	}
	days := maps.Clone(w.Past)
	if days == nil {
		days = map[string][]Ate{}
	}
	days[today] = w.Diary
	judged := func(e domain.MacroEntry) bool {
		_, mentioned := days[e.Date]
		return e.Date == today && w.Diary != nil || mentioned && !slices.ContainsFunc(before.Diary, func(b domain.MacroEntry) bool { return b.ID == e.ID })
	}
	others := func(s State) State { return State{Diary: slices.DeleteFunc(slices.Clone(s.Diary), judged)} }
	unchanged(inDiary, others(before), others(now), report)
	entries := slices.DeleteFunc(slices.Clone(now.Diary), func(e domain.MacroEntry) bool { return !judged(e) })
	for day, meals := range days {
		on := ""
		if day != today {
			on = " on " + day
		}
		for _, a := range meals {
			kcal, found := 0.0, false
			entries = slices.DeleteFunc(entries, func(e domain.MacroEntry) bool {
				same := e.Date == day && e.Person == a.Who && e.Meal == a.Meal && matches(e.Name, a.What)
				if same {
					kcal, found = kcal+e.Kcal, true
				}
				return same
			})
			switch {
			case !found:
				report("the diary has no %s for %s at %s%s", a.What, names[a.Who], a.Meal, on)
			case !a.Kcal.has(kcal):
				report("the diary has %.0f kcal of %s for %s at %s%s, and not %s", kcal, a.What, names[a.Who], a.Meal, on, a.Kcal)
			}
		}
	}
	for _, e := range entries {
		report("the diary should not have: %s", eaten(e))
	}
}

func (w Want) fridge(before, now State, report func(string, ...any)) {
	was := map[int64]domain.Product{}
	for _, p := range before.Fridge {
		was[p.ID] = p
	}
	expected, missing := map[int64]Stock{}, slices.Clone(w.New)
	for _, s := range w.Fridge {
		at := slices.IndexFunc(now.Fridge, func(p domain.Product) bool { return p.Name == s.What })
		if at < 0 {
			report("%s is not in the fridge any more", s.What)
			continue
		}
		expected[now.Fridge[at].ID] = s
	}
	for _, p := range now.Fridge {
		old, known := was[p.ID]
		delete(was, p.ID)
		s, wanted := expected[p.ID]
		if at := slices.IndexFunc(missing, func(name string) bool { return matches(p.Name, name) }); !known && at >= 0 {
			missing = slices.Delete(missing, at, at+1)
			continue
		}
		if !known {
			report("the fridge should not have a new product: %s", p.Name)
			continue
		}
		if !wanted {
			s.Left = -1
		}
		judgeProduct(old, p, s, report)
	}
	for _, name := range missing {
		report("the fridge has no new %s", name)
	}
	for _, p := range was {
		if !slices.ContainsFunc(w.Fridge, func(s Stock) bool { return s.What == p.Name }) {
			report("%s is gone from the fridge", p.Name)
		}
	}
}

// judgeProduct looks at one product of the fridge. Without a wanted amount, it must have as much as before.
func judgeProduct(old, p domain.Product, want Stock, report func(string, ...any)) {
	switch {
	case want.Left < 0 && old.Level() != p.Level():
		report("%s should still be %q, and not %q", p.Name, old.Level(), p.Level())
	case want.Left >= 0 && (p.Quantity == nil || math.Abs(*p.Quantity-want.Left) > max(0.05, 0.01*want.Left)):
		report("%s should be %s, and not %q", p.Name, domain.FormatAmount(want.Left, p.DefaultUnit), p.Level())
	}
	if want.Kcal > 0 {
		if math.Abs(p.Kcal-want.Kcal) > 0.5 {
			report("%s should have %g kcal, and not %g", p.Name, want.Kcal, p.Kcal)
		}
		old.Kcal = p.Kcal
	}
	kept := details(p)
	if p.Name != old.Name {
		report("%s has another name now: %s", old.Name, p.Name)
	}
	for _, detail := range details(old) {
		if !slices.Contains(kept, detail) {
			report("%s has lost: %s", p.Name, detail)
		}
	}
}

func (w Want) recipes(before, now State, report func(string, ...any)) {
	was, is := byID(before.Recipes), byID(now.Recipes)
	for _, d := range w.Recipes {
		var old, recipe domain.Recipe
		for id, r := range was {
			if d.Was != "" && r.Title == d.Was {
				old, recipe = r, is[id]
				delete(was, id)
				delete(is, id)
			}
		}
		if d.Was == "" {
			for id, r := range is {
				if _, known := was[id]; !known && recipe.ID == 0 && matches(r.Title, d.Title) {
					recipe = r
					delete(is, id)
				}
			}
		}
		switch {
		case d.Title == "" && recipe.ID != 0:
			report("the recipe %s is still there", recipe.Title)
		case d.Title != "" && recipe.ID == 0:
			report("there is no recipe %s", d.Title)
		case d.Title != "":
			judgeRecipe(old, recipe, d, report)
		}
	}
	for id, r := range is {
		if _, known := was[id]; !known {
			report("there should not be a new recipe: %s", r.Title)
		}
	}
	rest := func(all map[int64]domain.Recipe) (s State) {
		for id := range was { // new ones have been reported
			if r, there := all[id]; there {
				s.Recipes = append(s.Recipes, r)
			}
		}
		return s
	}
	unchanged(inRecipes, rest(was), rest(is), report)
}

func byID(recipes []domain.Recipe) map[int64]domain.Recipe {
	all := map[int64]domain.Recipe{}
	for _, r := range recipes {
		all[r.ID] = r
	}
	return all
}

func judgeRecipe(old, recipe domain.Recipe, want Dish, report func(string, ...any)) {
	if !matches(recipe.Title, want.Title) {
		report("the recipe is called %s, and not %s", recipe.Title, want.Title)
	}
	if recipe.IsPlanned != want.Planned {
		report("%s: planned is %t, and not %t", recipe.Title, recipe.IsPlanned, want.Planned)
	}
	if want.Kcal != (Range{}) && !want.Kcal.has(recipe.Nutrition.Kcal) {
		report("%s has %.0f kcal, and not %s", recipe.Title, recipe.Nutrition.Kcal, want.Kcal)
	}
	left := slices.Clone(recipe.Ingredients)
	take := func(name, amount string) {
		at := slices.IndexFunc(left, func(i domain.Ingredient) bool { return matches(i.Name, name) })
		if at < 0 {
			report("%s has no %s", recipe.Title, name)
			return
		}
		if !sameAmount(left[at], amount) {
			report("%s has %s of %s, and not %s", recipe.Title, cmp.Or(left[at].Quantity(), "some"), name, amount)
		}
		left = slices.Delete(left, at, at+1)
	}
	for name, amount := range want.With {
		if amount != gone {
			take(name, amount)
		} else if slices.ContainsFunc(recipe.Ingredients, func(i domain.Ingredient) bool { return matches(i.Name, name) }) {
			report("%s still has %s", recipe.Title, name)
		}
	}
	for _, i := range old.Ingredients {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(want.With)), func(name string) bool { return matches(i.Name, name) }) {
			take(i.Name, i.Quantity())
		}
	}
	for _, i := range left {
		if i.Amount > 0 && i.Unit != "tsp" { // salt and pepper are welcome
			report("%s should not have %s of %s", recipe.Title, i.Quantity(), i.Name)
		}
	}
}

// sameAmount compares an ingredient with an amount such as "200 g". Two tablespoons are 30 ml.
func sameAmount(i domain.Ingredient, amount string) bool {
	want, unit, _ := domain.ParseAmount(amount)
	got, inGrams := domain.ProductDraft{}.Grams(i.Amount, i.Unit)
	grams, wantGrams := domain.ProductDraft{}.Grams(want, unit)
	if inGrams && wantGrams {
		return math.Abs(got-grams) <= 0.02*grams
	}
	return i.Amount == want && (i.Unit == unit || want == 0)
}

func (w Want) list(before, now State, report func(string, ...any)) {
	if w.List == nil {
		unchanged(inList, before, now, report)
		return
	}
	var open []string
	for _, i := range now.List {
		if !i.IsBought {
			open = append(open, i.Name)
		}
	}
	judgeNames(inList, w.List, open, report)
}

func (w Want) tasks(before, now State, report func(string, ...any)) {
	if w.Tasks == nil {
		unchanged(inTasks, before, now, report)
		return
	}
	var open []string
	for _, t := range now.Tasks {
		if !t.IsCompleted {
			open = append(open, t.Title)
		}
	}
	judgeNames(inTasks, w.Tasks, open, report)
}

func (w Want) feedback(before, now State, report func(string, ...any)) {
	if w.Feedback == nil {
		unchanged(inFeedback, before, now, report)
		return
	}
	var texts []string
	for _, f := range now.Feedback {
		texts = append(texts, f.Text)
	}
	judgeNames(inFeedback, w.Feedback, texts, report)
}

func (w Want) messages(_, now State, report func(string, ...any)) {
	judgeNames(inMessages, w.Messages, now.Messages, report)
}

// judgeNames compares names that have no order.
func judgeNames(area string, want, got []string, report func(string, ...any)) {
	for _, name := range want {
		at := slices.IndexFunc(got, func(g string) bool { return matches(g, name) })
		if at < 0 {
			report("%s: %s is missing", area, name)
			continue
		}
		got = slices.Delete(got, at, at+1)
	}
	for _, name := range got {
		report("%s: %s should not be there", area, name)
	}
}

func (w Want) timers(before, now State, report func(string, ...any)) {
	if w.Timers == nil {
		unchanged(inTimers, before, now, report)
		return
	}
	left := slices.Clone(now.Timers)
	for _, c := range w.Timers {
		at := slices.IndexFunc(left, func(t domain.KitchenTimer) bool { return matches(t.Name, c.Name) })
		if at < 0 {
			report("there is no timer for %s", c.Name)
			continue
		}
		t := left[at]
		left = slices.Delete(left, at, at+1)
		if minutes := float64(t.Seconds) / 60; t.Paused() != slices.Contains(w.Waiting, c.Name) || math.Abs(minutes-c.Minutes) > 1.2 { // it runs while people talk
			report("the timer for %s has %.1f minutes (paused: %t), and not %g", c.Name, minutes, t.Paused(), c.Minutes)
		}
	}
	for _, t := range left {
		report("there should not be a timer for %s", t.Name)
	}
}

// calories are all numbers of the app that an answer can be about.
func (s State) calories() []float64 {
	var shown []float64
	meals := map[string]float64{} // together, for one person or both
	for _, e := range s.Diary {
		shown = append(shown, e.Kcal)
		if e.Date == today {
			meals[""] += e.Kcal
			meals[e.Person] += e.Kcal
			meals[e.Meal] += e.Kcal
			meals[e.Person+e.Meal] += e.Kcal
			meals[e.Name] += e.Kcal
		}
	}
	for _, kcal := range meals {
		shown = append(shown, kcal, 2000-kcal) // what is left of the goal
	}
	for _, r := range s.Recipes {
		shown = append(shown, r.Nutrition.Kcal, r.Nutrition.Kcal/float64(max(1, r.Servings)))
	}
	for _, p := range s.Fridge {
		shown = append(shown, p.Kcal)
		if p.GramsPerPiece != nil {
			shown = append(shown, p.Kcal**p.GramsPerPiece/100)
		}
	}
	return append(shown, 2000)
}

var (
	numberPattern  = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	groupedPattern = regexp.MustCompile(`^\d{1,3}(?:[.,]\d{3})+$`)
	energyPattern  = regexp.MustCompile(`(?i)^\s*(?:kcal|calories|kilocalories|kalorien)`)
)

// numbers returns those in a text, or only the calories.
func numbers(text string, energy bool) []float64 {
	var found []float64
	for _, at := range numberPattern.FindAllStringIndex(text, -1) {
		if energy && !energyPattern.MatchString(text[at[1]:]) {
			continue
		}
		digits := text[at[0]:at[1]]
		if groupedPattern.MatchString(digits) {
			digits = strings.NewReplacer(".", "", ",", "").Replace(digits)
		}
		if n, err := strconv.ParseFloat(strings.Replace(digits, ",", ".", 1), 64); err == nil {
			found = append(found, n)
		}
	}
	return found
}
