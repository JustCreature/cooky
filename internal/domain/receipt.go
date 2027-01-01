package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Receipt says what is true after a change of the diary, so that nobody has to guess.
type Receipt struct {
	Entries []EatenLine `json:"entries" nullable:"false" doc:"The diary entries that have changed, as they are now. Empty after a deletion"`
	Removed *EatenLine  `json:"removed,omitempty" doc:"The entry that is gone"`
	Dish    *DishState  `json:"dish,omitempty" doc:"The dish that they ate from. Not there when it is gone, or when the food was no dish"`
	Missing []Missing   `json:"missing" nullable:"false" doc:"What is not in the calories, and why. With anything in here, they are only \"at least\""`
	Fridge  []StockMove `json:"fridge" nullable:"false" doc:"What the fridge gave or got back. Products are only here when it knows how much there is of them"`
	Similar []EatenLine `json:"similar" nullable:"false" doc:"Other entries of the same food, for the same person, day and meal. When nobody ate a second portion, they are duplicates"`
}

// LoggedEntry is a new diary entry with its receipt.
type LoggedEntry struct {
	MacroEntry
	Receipt
}

// EatenLine is a diary entry on a receipt, without the parts of a dish.
type EatenLine struct {
	ID     int64  `json:"id"`
	Date   string `json:"date" format:"date"`
	Person string `json:"person" enum:"person1,person2"`
	Meal   string `json:"meal" enum:"breakfast,lunch,dinner,snack"`
	Name   string `json:"name"`
	Amount string `json:"amount,omitempty" example:"50%"`
	Macros
}

// DishState is a dish on a receipt.
type DishState struct {
	ID        int64        `json:"id"`
	RecipeID  *int64       `json:"recipe_id,omitempty"`
	Cooked    bool         `json:"cooked" doc:"In the app, or improvised. Otherwise it was only logged: the fridge gave its ingredients with the first entry, and gets them back with the last one"`
	CookedOn  string       `json:"cooked_on" format:"date" doc:"Or logged, when nobody has cooked it. A cooked dish from a day before the entry means that they ate leftovers, and nothing has left the fridge"`
	Left      *float64     `json:"left_percent,omitempty" example:"20" doc:"How much of a cooked dish nobody has logged yet. Below 0, people have logged more than there was"`
	Parts     int          `json:"parts" doc:"How many ingredients it has, also those in missing"`
	Differs   []Difference `json:"differs" nullable:"false" doc:"What is not as its recipe says now"`
	Unplanned bool         `json:"unplanned,omitempty" doc:"The recipe was planned until now. It is off the plan and off the shopping list, because it was eaten"`
}

// Portions are never exact: three times 33.4% are all of a dish.
const portionSlack = 0.005

// Serves reports whether there is enough of a dish left for another portion, after these portions together.
func Serves(eaten, portion float64) bool { return eaten+portion <= 1+portionSlack }

// LeftOf is how many percent of a dish are left after these portions together.
func LeftOf(eaten float64) float64 {
	if math.Abs(1-eaten) <= portionSlack {
		return 0
	}
	return hundredths(100 * (1 - eaten))
}

// Difference is something that a dish has in another amount than its recipe.
type Difference struct {
	Name   string `json:"name"`
	Dish   string `json:"dish,omitempty" example:"150 g" doc:"Not there when it is only in the recipe"`
	Recipe string `json:"recipe,omitempty" example:"200 g" doc:"Not there when it is only in the dish"`
}

// Missing is an ingredient whose calories nobody knows.
type Missing struct {
	PartID int64  `json:"part_id,omitempty" doc:"Of a dish, to correct it with its grams"`
	Name   string `json:"name"`
	Amount string `json:"amount" example:"1 pcs"`
	Reason string `json:"reason" enum:"weight,nutrition,product"`
	Why    string `json:"why" example:"the weight of one piece of Burger Buns is not known"`
}

// StockMove is what a change has done to a product of the fridge.
type StockMove struct {
	ProductID int64  `json:"product_id"`
	Name      string `json:"name"`
	Taken     string `json:"taken,omitempty" example:"200 g" doc:"Out of the fridge"`
	Returned  string `json:"returned,omitempty" example:"2 pcs" doc:"Back into it"`
	Left      string `json:"left" example:"low, 100 g" doc:"What there is now"`
}

// Line is the entry on a receipt.
func (e MacroEntry) Line() EatenLine {
	return EatenLine{ID: e.ID, Date: e.Date, Person: e.Person, Meal: e.Meal, Name: e.Name, Amount: e.Amount, Macros: e.Macros}
}

// lacks says what is missing about a part, or nothing.
func (p DishPart) lacks() *Missing {
	if p.Missing == "" {
		return nil
	}
	return &Missing{PartID: p.ID, Name: p.Name, Amount: p.text(), Reason: p.Missing, Why: p.why()}
}

func (p DishPart) why() string {
	switch p.Missing {
	case MissingNutrition:
		return "the nutrition of " + p.Name + " is not known"
	case MissingProduct:
		return p.Name + " is not linked to a product of the fridge"
	}
	one := "piece"
	if strings.HasSuffix(p.Amount, " pack") {
		one = "package"
	}
	return fmt.Sprintf("the weight of one %s of %s is not known", one, p.Name)
}

func (p DishPart) text() string {
	if p.Amount != "" {
		return p.Amount
	}
	return FormatAmount(p.InDish, "g")
}

// Calculate fills in what the recipe contains, and what nobody knows about it.
func (r *Recipe) Calculate(products []Product) {
	total := Nutrition{Missing: []Missing{}}
	var blend Blend
	for at := range r.Ingredients {
		i := &r.Ingredients[at]
		if i.Amount <= 0 { // "to taste"
			continue
		}
		part := i.part(products)
		i.IsEstimated = part.IsEstimated
		if missing := part.lacks(); missing != nil {
			missing.Name = i.Name // as people read it in the recipe
			total.Missing = append(total.Missing, *missing)
			continue
		}
		total.Macros = total.Plus(part.Whole)
		blend.Add(part.Whole.Kcal, part.Origin)
	}
	total.Origin = blend.Origin()
	r.Nutrition = total
}

// List writes down the entries that have changed, or the one that is gone, with what is missing in them and with others of the day that could be duplicates.
func (r *Receipt) List(entries []MacroEntry, removed bool, day []MacroEntry) {
	r.Entries, r.Missing, r.Similar = []EatenLine{}, []Missing{}, []EatenLine{}
	for _, e := range entries {
		line := e.Line()
		if removed {
			r.Removed = &line
		} else {
			r.Entries = append(r.Entries, line)
			r.lack(e.Parts)
		}
		for _, other := range day {
			known := slices.ContainsFunc(r.Similar, func(l EatenLine) bool { return l.ID == other.ID })
			if !known && other.ID != e.ID && e.sameMeal(other) && e.sameFood(other) {
				r.Similar = append(r.Similar, other.Line())
			}
		}
	}
}

func (r *Receipt) lack(parts []DishPart) {
	for _, p := range parts {
		missing := p.lacks()
		if missing != nil && !slices.ContainsFunc(r.Missing, func(m Missing) bool { return m.PartID == p.ID }) { // both people ate of it
			r.Missing = append(r.Missing, *missing)
		}
	}
}

func (e MacroEntry) sameFood(o MacroEntry) bool {
	same := func(a, b *int64) bool { return a != nil && b != nil && *a == *b }
	return same(e.ProductID, o.ProductID) || same(e.DishID, o.DishID) || same(e.RecipeID, o.RecipeID) || strings.EqualFold(e.Name, o.Name)
}

// Moved is what the fridge gave or got back between two looks into it.
func Moved(before, after []Product) []StockMove {
	moves := []StockMove{}
	for _, p := range after {
		at := slices.IndexFunc(before, func(b Product) bool { return b.ID == p.ID })
		if at < 0 || p.Quantity == nil || before[at].Quantity == nil || *p.Quantity == *before[at].Quantity {
			continue
		}
		move := StockMove{ProductID: p.ID, Name: p.Name, Left: p.Level()}
		if more := *p.Quantity - *before[at].Quantity; more > 0 {
			move.Returned = FormatAmount(more, p.DefaultUnit)
		} else {
			move.Taken = FormatAmount(-more, p.DefaultUnit)
		}
		moves = append(moves, move)
	}
	return moves
}

// Differs compares a dish with its recipe. The same words mean the same amount, also when nobody knew the weight of a piece at the time.
func Differs(dish, recipe []DishPart) []Difference {
	all := []Difference{}
	for _, p := range recipe {
		in := slices.DeleteFunc(slices.Clone(dish), func(q DishPart) bool { return !q.Same(p) })
		if len(in) == 0 {
			all = append(all, Difference{Name: p.Name, Recipe: p.text()})
			continue
		}
		if !slices.ContainsFunc(in, p.asMuch) {
			all = append(all, Difference{Name: p.Name, Dish: in[0].text(), Recipe: p.text()})
		}
	}
	for _, p := range dish {
		if !slices.ContainsFunc(recipe, p.Same) {
			all = append(all, Difference{Name: p.Name, Dish: p.text()})
		}
	}
	return all
}

func (p DishPart) asMuch(o DishPart) bool {
	return p.Amount != "" && p.Amount == o.Amount || p.InDish > 0 && math.Abs(p.InDish-o.InDish) < 0.5
}
