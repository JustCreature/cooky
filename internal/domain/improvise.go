package domain

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Kinds and states of a CookingNote.
const (
	NoteSaid  = "said"
	NoteTimer = "timer"

	NotePending = "pending"
	NoteDone    = "done"
	NoteFailed  = "failed"

	WritingQueued = "queued"
	WritingFailed = "failed"
)

// LongestNote is how much people can say at once, in letters.
const LongestNote = 1000

// CookingNote is what somebody has done or added while they improvise a dish.
type CookingNote struct {
	ID    int64     `json:"id"`
	Kind  string    `json:"kind" enum:"said,timer" doc:"A timer writes its own notes"`
	Text  string    `json:"text"`
	State string    `json:"state" enum:"pending,done,failed" doc:"pending until its ingredients are in the dish. After failed, somebody has to add them by hand"`
	At    time.Time `json:"at"`
}

// ImprovisationSummary is what the list of improvisations shows.
type ImprovisationSummary struct {
	ID           int64      `json:"id" doc:"Also its id at /api/recipes, for changes of its name and ingredients"`
	Title        string     `json:"title"`
	IsNamed      bool       `json:"is_named" doc:"By people. Otherwise the name comes from the notes, and can change with them"`
	CookingSince *time.Time `json:"cooking_since,omitempty" doc:"Only of the one that they cook now. All others are paused, and somebody can go on with them"`
	SpentSec     int        `json:"spent_sec" doc:"How long they have cooked it before that"`
	Writing      string     `json:"writing,omitempty" enum:"queued,failed" doc:"Whether its recipe is being written"`
	RecipeID     *int64     `json:"recipe_id,omitempty" doc:"The recipe that was written of it"`
	CreatedAt    time.Time  `json:"created_at"`
	DishID       *int64     `json:"-"` // of the diary
}

// Improvisation is a dish that people cook without a recipe. They can always go on with it, correct it, and write its recipe.
type Improvisation struct {
	ImprovisationSummary
	Ingredients []Ingredient  `json:"ingredients" nullable:"false" doc:"What is in it. 0 when nobody has said how much"`
	Nutrition   Nutrition     `json:"nutrition" doc:"Of all of it, calculated from the fridge products"`
	Unknown     []string      `json:"unknown" nullable:"false" doc:"Ingredients that its calories are without, because nobody has said how much there is of them, or the fridge does not know their weight or calories"`
	Notes       []CookingNote `json:"notes" nullable:"false" doc:"What they did and added, the oldest first"`
	Questions   []string      `json:"questions" nullable:"false" doc:"What nobody has said yet, and the recipe or the diary needs"`
	Eaten       []Share       `json:"eaten" nullable:"false" doc:"Who has eaten how much of it, in the diary"`
	CanUndo     bool          `json:"can_undo" doc:"The last change of its ingredients can be taken back"`
}

// Spent is how long people have cooked it until now.
func (i ImprovisationSummary) Spent(now time.Time) time.Duration {
	spent := time.Duration(i.SpentSec) * time.Second
	if i.CookingSince != nil {
		spent += max(0, now.Sub(*i.CookingSince))
	}
	return spent
}

// Share is the part of a dish that a person has eaten.
type Share struct {
	Person  string  `json:"person" enum:"person1,person2"`
	Percent float64 `json:"percent"`
	Date    string  `json:"date" format:"date"`
	Meal    string  `json:"meal" enum:"breakfast,lunch,dinner,snack"`
}

// Split says what of an improvisation is a dish of its own.
type Split struct {
	Title         string  `json:"title" minLength:"1" maxLength:"200" doc:"Of the new one, such as Greek salad"`
	RestTitle     string  `json:"rest_title,omitempty" maxLength:"200" doc:"A new name for what stays, when its old one has the new dish in it: Tofu instead of Tofu with salad"`
	IngredientIDs []int64 `json:"ingredient_ids,omitempty" maxItems:"100" doc:"What goes into the new one"`
	NoteIDs       []int64 `json:"note_ids,omitempty" maxItems:"1000" doc:"What they have said about it. Its recipe is written of these"`
}

// Contents is how much of each product is in the dish, in grams. Products whose weight nobody knows are missing.
func (r Recipe) Contents(products []Product) []PartAmount {
	all := []PartAmount{}
	for _, i := range r.Ingredients {
		at := slices.IndexFunc(products, func(p Product) bool { return i.IsOf(p.ID) })
		if at < 0 {
			continue
		}
		grams, ok := products[at].Grams(i.Amount, i.Unit)
		if !ok || grams <= 0 {
			continue
		}
		if same := slices.IndexFunc(all, func(a PartAmount) bool { return a.ProductID == products[at].ID }); same >= 0 {
			all[same].Grams += grams
			continue
		}
		all = append(all, PartAmount{ProductID: products[at].ID, Grams: grams})
	}
	return all
}

// Holds is what has to change about the ingredients so that this many grams of a product are in the dish.
func (r Recipe) Holds(p Product, grams float64) (changes []IngredientChange) {
	for _, i := range r.Ingredients {
		if !i.IsOf(p.ID) {
			continue
		}
		per, ok := p.Grams(1, i.Unit)
		if grams < crumb || !ok || per <= 0 {
			changes = append(changes, IngredientChange{ID: i.ID, Remove: true})
			continue
		}
		amount := hundredths(grams / per)
		changes, grams = append(changes, IngredientChange{ID: i.ID, Amount: &amount}), 0 // it can be in the list twice
	}
	if grams >= crumb {
		changes = append(changes, IngredientChange{ProductID: &p.ID, Name: p.Name, Amount: &grams, Unit: "g", StoreCategory: p.Category})
	}
	return changes
}

// Differences is what has to change about a dish so that it has only these contents. What was a product that is gone stays in there.
func Differences(parts []DishPart, contents []PartAmount) []PartAmount {
	for _, p := range parts {
		if p.ProductID != nil && !slices.ContainsFunc(contents, func(a PartAmount) bool { return a.ProductID == *p.ProductID }) {
			contents = append(contents, PartAmount{ID: p.ID})
		}
	}
	return contents
}

// EatenDish is a dish with what people have eaten of it.
type EatenDish struct {
	Parts []DishPart
	Eaten []MacroEntry
}

// Join returns who ate what of two dishes that turn out to be one, with these parts. What each of them ate does not change. A dish that nobody
// has logged was eaten like the other one.
func Join(one, other EatenDish, parts []DishPart) []MacroEntry {
	var all []MacroEntry
	for _, e := range slices.Concat(one.Eaten, other.Eaten) {
		if slices.ContainsFunc(all, func(before MacroEntry) bool { return before.Person == e.Person }) {
			continue
		}
		mine := slices.Clone(parts)
		for i := range mine {
			p := &mine[i]
			p.Grams = one.ate(e, *p) + other.ate(e, *p)
			p.Own = math.Abs(p.Grams-p.InDish*e.Portion) > crumb
		}
		e.Serve(e.Portion, mine)
		all = append(all, e)
	}
	return all
}

// ate is how much of a part the person of this entry had, in grams.
func (s EatenDish) ate(entry MacroEntry, part DishPart) (grams float64) {
	if len(s.Eaten) == 0 {
		for _, p := range s.Parts {
			if p.Same(part) {
				grams += p.InDish * entry.Portion
			}
		}
	}
	for _, e := range s.Eaten {
		for _, p := range e.Parts {
			if e.Person == entry.Person && p.Same(part) {
				grams += p.Grams
			}
		}
	}
	return grams
}

// Same reports whether two parts are the same food.
func (p DishPart) Same(other DishPart) bool {
	if p.ProductID == nil || other.ProductID == nil {
		return p.ProductID == other.ProductID && strings.EqualFold(p.Name, other.Name)
	}
	return *p.ProductID == *other.ProductID
}
