package domain

// Macros is an amount of energy (kcal) and nutrients (grams).
type Macros struct {
	Kcal    float64 `json:"kcal" minimum:"0" maximum:"20000"`
	Protein float64 `json:"protein" minimum:"0" maximum:"2000"`
	Fat     float64 `json:"fat" minimum:"0" maximum:"2000"`
	Carbs   float64 `json:"carbs" minimum:"0" maximum:"2000"`
}

// Plus adds two amounts.
func (m Macros) Plus(o Macros) Macros {
	return Macros{m.Kcal + o.Kcal, m.Protein + o.Protein, m.Fat + o.Fat, m.Carbs + o.Carbs}
}

// Times multiplies an amount.
func (m Macros) Times(factor float64) Macros {
	return Macros{m.Kcal * factor, m.Protein * factor, m.Fat * factor, m.Carbs * factor}
}

// In returns the macros of some grams of a product.
func (d ProductDraft) In(grams float64) Macros {
	return Macros{d.Kcal, d.Protein, d.Fat, d.Carbs}.Times(grams / 100)
}

// Grams converts an amount of a product. It returns false when the weight of a piece is not known.
// Millilitres count as grams, because labels of liquids are per 100 ml.
func (d ProductDraft) Grams(amount float64, unit string) (float64, bool) {
	switch unit {
	case "g", "ml":
		return amount, true
	case "tbsp":
		return amount * 15, true
	case "tsp":
		return amount * 5, true
	case "pcs":
		if d.GramsPerPiece != nil {
			return amount * *d.GramsPerPiece, true
		}
	}
	return 0, false
}

// Nutrition is what a whole recipe contains, as far as the fridge knows its ingredients.
type Nutrition struct {
	Macros
	Origin
	Missing []string `json:"missing" nullable:"false" doc:"Ingredients without nutrition data; the totals do not include them"`
}

// Profile is one person of the household with their daily goals.
type Profile struct {
	Person      string `json:"person" enum:"me,wife"`
	DisplayName string `json:"display_name"`
	Goals       Macros `json:"goals"`
}

// MacroEntry is one line of the food diary.
type MacroEntry struct {
	ID     int64  `json:"id"`
	Date   string `json:"date" format:"date"`
	Person string `json:"person" enum:"me,wife"`
	Meal   string `json:"meal" enum:"breakfast,lunch,dinner,snack"`
	Name   string `json:"name"`
	Amount string `json:"amount,omitempty" example:"150 g"`
	Macros
	Origin
	SessionID *int64  `json:"-"`
	ProductID *int64  `json:"-"`
	Taken     float64 `json:"-"` // grams of the product that went out of the fridge with it
}

// NewEntry is a request to log food: a product with an amount, a part of a recipe, or a name with macros.
type NewEntry struct {
	Date      string  `json:"date" format:"date"`
	Person    string  `json:"person" enum:"me,wife"`
	Meal      string  `json:"meal" enum:"breakfast,lunch,dinner,snack"`
	ProductID int64   `json:"product_id,omitempty" doc:"Something from the fridge. The amount goes out of the fridge, too"`
	Amount    float64 `json:"amount,omitempty" minimum:"0" maximum:"10000" doc:"With product_id"`
	Unit      string  `json:"unit,omitempty" enum:"g,ml,pcs" default:"g"`
	RecipeID  int64   `json:"recipe_id,omitempty"`
	Percent   float64 `json:"percent,omitempty" minimum:"0" maximum:"100" doc:"The part of the whole dish that this person ate, such as 50 when two people share it. Required with recipe_id, optional with macros"`
	Name      string  `json:"name,omitempty" maxLength:"120" doc:"For food that is neither a product nor a recipe. Short and without its parts, such as Döner"`
	Macros    *Macros `json:"macros,omitempty" doc:"With name. Together with percent, these are the values of the whole dish, and the app calculates the part"`
	// Products and recipes bring their own origin.
	Source     string `json:"source,omitempty" enum:"manual,estimate" default:"manual" doc:"With macros: typed by a person or estimated by an AI"`
	Confidence *int   `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"With source estimate: how sure the estimate is, in percent"`
}

// EntryChange corrects a diary entry. What is missing stays as it was.
type EntryChange struct {
	Date   string   `json:"date,omitempty" format:"date"`
	Person string   `json:"person,omitempty" enum:"me,wife"`
	Meal   string   `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack"`
	Name   string   `json:"name,omitempty" maxLength:"120"`
	Amount *string  `json:"amount,omitempty" maxLength:"60" doc:"The portion as text, such as 250 g. It does not change the calories"`
	Times  *float64 `json:"times,omitempty" exclusiveMinimum:"0" maximum:"100" doc:"For another portion of the same food: 1.4 when it was 70% instead of 50%. Multiplies the values and what the fridge has lost, and keeps the source. Not together with macros"`
	Macros *Macros  `json:"macros,omitempty" doc:"Values that a person knows better, of what was eaten and not per 100 g. The source becomes manual"`
}

// DayTotal sums up what one person ate on one day.
type DayTotal struct {
	Date   string `json:"date" format:"date"`
	Person string `json:"person" enum:"me,wife"`
	Macros
	Origin
}
