package domain

// Macros is an amount of energy (kcal) and nutrients (grams).
type Macros struct {
	Kcal    float64 `json:"kcal" minimum:"0" maximum:"20000"`
	Protein float64 `json:"protein" minimum:"0" maximum:"2000"`
	Fat     float64 `json:"fat" minimum:"0" maximum:"2000"`
	Carbs   float64 `json:"carbs" minimum:"0" maximum:"2000"`

	Fiber          float64 `json:"fiber" doc:"As far as it is known, see fiber_unknown_kcal. The carbs do not include it"`
	FiberEstimated float64 `json:"fiber_estimated,omitempty" doc:"How many grams of the fiber are only an estimate"`
	FiberUnknown   float64 `json:"fiber_unknown_kcal,omitempty" doc:"Calories of the food whose fiber nobody knows. Above 0, there is more fiber than the app can say: at least that much"`
}

// Plus adds two amounts.
func (m Macros) Plus(o Macros) Macros {
	return Macros{
		m.Kcal + o.Kcal, m.Protein + o.Protein, m.Fat + o.Fat, m.Carbs + o.Carbs,
		m.Fiber + o.Fiber, m.FiberEstimated + o.FiberEstimated, m.FiberUnknown + o.FiberUnknown,
	}
}

// Times multiplies an amount.
func (m Macros) Times(factor float64) Macros {
	return Macros{
		m.Kcal * factor, m.Protein * factor, m.Fat * factor, m.Carbs * factor,
		m.Fiber * factor, m.FiberEstimated * factor, m.FiberUnknown * factor,
	}
}

// In returns the macros of some grams of a product.
func (d ProductDraft) In(grams float64) Macros {
	return GivenMacros{d.Kcal, d.Protein, d.Fat, d.Carbs, d.Fiber}.Macros(d.FiberSource).Times(grams / 100)
}

// Grams converts an amount of a product. It returns false when the weight of a piece, or what a package holds, is not known.
// Millilitres count as grams, because labels of liquids are per 100 ml.
func (d ProductDraft) Grams(amount float64, unit string) (float64, bool) {
	switch unit {
	case "g", "ml":
		return amount, true
	case "tbsp":
		return amount * 15, true
	case "tsp":
		return amount * 5, true
	case inPieces:
		if d.GramsPerPiece != nil {
			return amount * *d.GramsPerPiece, true
		}
	case inPackages:
		if d.Package != nil {
			return d.Grams(amount**d.Package, d.DefaultUnit)
		}
	}
	return 0, false
}

// Nutrition is what a whole recipe contains, as far as the fridge knows its ingredients.
type Nutrition struct {
	Macros
	Origin
	Missing []Missing `json:"missing" nullable:"false" doc:"Ingredients that the totals do not include, with the reason"`
}

// MacroEntry is one line of the food diary.
type MacroEntry struct {
	ID     int64  `json:"id"`
	Date   string `json:"date" format:"date"`
	Person string `json:"person" enum:"person1,person2"`
	Meal   string `json:"meal" enum:"breakfast,lunch,dinner,snack"`
	Name   string `json:"name"`
	Amount string `json:"amount,omitempty" example:"150 g"`
	Macros
	Origin
	RecipeID  *int64     `json:"recipe_id,omitempty" doc:"Of a dish. The recipe can be another one by now"`
	DishID    *int64     `json:"dish_id,omitempty" doc:"The same for everybody who ate from this dish"`
	Percent   *float64   `json:"percent,omitempty" doc:"Of a dish: the portion of this person"`
	Parts     []DishPart `json:"parts,omitempty" nullable:"false" doc:"What was in the dish"`
	Portion   float64    `json:"-"`
	TypedOver *int64     `json:"-"` // the dish that it came from, before somebody has typed other values. It is still a portion of that
	ProductID *int64     `json:"product_id,omitempty" doc:"Something from the fridge, as long as that has it"`
	Eaten     float64    `json:"eaten_grams,omitempty" doc:"Of food from the fridge: how much of it that was"`
	Taken     float64    `json:"-"` // how many of them went out of the fridge, which may have had less
	Left      string     `json:"left,omitempty" example:"have, 340 ml" doc:"What the fridge has of it afterwards. Only in the answer to logging it"`
}

// crumb is less food, in grams, than anybody logs. A smaller difference comes from calculating.
const crumb = 0.01

// MoveStock makes the fridge follow an entry that was about another amount before, or about nothing. When the fridge did not
// have all of that, it has nothing to do with an even larger portion: what is there now was bought or counted after the meal.
func (e *MacroEntry) MoveStock(d *ProductDraft, before float64) {
	switch {
	case e.Eaten < before:
		back := max(0, e.Taken-e.Eaten)
		d.GiveBack(back)
		e.Taken -= back
	case e.Taken > before-crumb:
		e.Taken += d.Use(e.Eaten - before)
	}
}

// NewEntry is a request to log food: a product with an amount, a part of a recipe, or a name with macros.
type NewEntry struct {
	Date      string       `json:"date" format:"date"`
	Person    string       `json:"person" enum:"person1,person2"`
	Meal      string       `json:"meal" enum:"breakfast,lunch,dinner,snack"`
	ProductID int64        `json:"product_id,omitempty" doc:"Something from the fridge. The amount goes out of the fridge, too"`
	Amount    float64      `json:"amount,omitempty" minimum:"0" maximum:"10000" doc:"With product_id or per_100g. Together with percent, the amount that people share"`
	Unit      string       `json:"unit,omitempty" enum:"g,ml,pcs,pack" doc:"pcs when the weight of a piece is known, and pack when it is known what a package holds. Without it, the unit of the product, and otherwise g"`
	RecipeID  int64        `json:"recipe_id,omitempty"`
	Percent   *float64     `json:"percent,omitempty" exclusiveMinimum:"0" maximum:"100" doc:"The part of the whole dish that this person ate, such as 50 when two people share it. Required with recipe_id, optional with product_id and macros"`
	Name      string       `json:"name,omitempty" maxLength:"120" doc:"For food that is neither a product nor a recipe. Short and without its parts, such as Döner"`
	Macros    *GivenMacros `json:"macros,omitempty" doc:"With name. Together with percent, these are the values of the whole dish, and the app calculates the part"`
	Per100    *GivenMacros `json:"per_100g,omitempty" doc:"With name and amount, instead of macros: values from a nutrition table or a barcode. The app calculates what was eaten, and remembers the package in the fridge"`
	Barcode   string       `json:"barcode,omitempty" pattern:"^[0-9]{8,14}$" doc:"Of the package it came from, with amount. The app looks it up in the fridge and in Open Food Facts, and compares it with per_100g. A nutrition table goes before the database"`
	Category  string       `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other" doc:"Of a package, for the fridge"`
	Package   float64      `json:"whole_package,omitempty" minimum:"0" maximum:"100000" doc:"Of a package, what all of it holds in g or ml, when the packaging or the person says so. The fridge keeps the rest of a new one"`
	Pieces    float64      `json:"pieces_per_package,omitempty" minimum:"0" maximum:"100000" doc:"Of a package, how many pieces are in it, such as 4 patties, when the packaging or the person says so"`
	Image     string       `json:"image,omitempty" pattern:"^[0-9a-f]{32}\\.jpg$" doc:"Of a package, an uploaded picture for the fridge. One from Open Food Facts goes before it"`
	Photos    []string     `json:"photos,omitempty" maxItems:"30" doc:"All photos that show this package, also only its barcode or nutrition table. For the fridge, too"`
	// Products and recipes bring their own origin.
	Source     string `json:"source,omitempty" enum:"manual,estimate,label,off" default:"manual" doc:"With macros or per_100g: typed by a person, estimated by an AI, read from a nutrition table, or from Open Food Facts"`
	Confidence *int   `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"How sure the values are, in percent. Required unless the source is manual"`
	Portion    string `json:"-"` // what the macros are of, such as "500 ml"
}

// Packaged reports whether the food came from a package that people can buy again: somebody has seen its barcode or its nutrition table.
func (n NewEntry) Packaged() bool {
	return n.Barcode != "" || n.Per100 != nil && (n.Source == SourceLabel || n.Source == SourceFacts)
}

// EntryChange corrects a diary entry. What is missing stays as it was.
type EntryChange struct {
	Percent *float64     `json:"percent,omitempty" exclusiveMinimum:"0" maximum:"100" doc:"Of a dish: another portion of this person. Not together with times"`
	Parts   []PartChange `json:"parts,omitempty" maxItems:"50" doc:"Of a dish: how much this person ate of some of its parts, when that was not their portion. The other person, the fridge and the recipe stay as they are"`

	Date     string       `json:"date,omitempty" format:"date"`
	Person   string       `json:"person,omitempty" enum:"person1,person2"`
	Meal     string       `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack"`
	Name     string       `json:"name,omitempty" maxLength:"120"`
	Amount   *string      `json:"amount,omitempty" maxLength:"60" doc:"The portion as text, such as 250 g. It does not change the calories"`
	Quantity *float64     `json:"quantity,omitempty" exclusiveMinimum:"0" maximum:"10000" doc:"Of food with a product_id: how much of it that really was, in unit. The app calculates the values and the amount, and the fridge follows. Not together with times"`
	Unit     string       `json:"unit,omitempty" enum:"g,ml,pcs,pack" doc:"Of quantity. Without it, the unit of the product"`
	Times    *float64     `json:"times,omitempty" exclusiveMinimum:"0" maximum:"100" doc:"For another portion of the same food: 1.4 when it was 70% instead of 50%. Multiplies the values and the amount, also of what the fridge has lost, and keeps the source. Not together with macros"`
	Macros   *GivenMacros `json:"macros,omitempty" doc:"Values that a person knows better, of what was eaten and not per 100 g. The source becomes manual"`
}

// Habit is something that people eat again and again.
type Habit struct {
	Name   string
	Amount string // the last time
	Times  int    // meals
}

// DayTotal sums up what one person ate on one day.
type DayTotal struct {
	Date   string `json:"date" format:"date"`
	Person string `json:"person" enum:"person1,person2"`
	Macros
	Origin
}
