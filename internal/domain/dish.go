package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Why nobody knows the calories of an ingredient.
const (
	MissingWeight    = "weight" // of one piece, or of a package
	MissingNutrition = "nutrition"
	MissingProduct   = "product" // it is not linked to the fridge
)

// DishPart is something that went into a dish, and how much of it one person ate.
type DishPart struct {
	ID        int64   `json:"id"`
	ProductID *int64  `json:"product_id,omitempty"`
	Name      string  `json:"name"`
	Amount    string  `json:"amount,omitempty" example:"1 pcs" doc:"In the whole dish, as the recipe said it. Only as long as nobody has corrected it, and not when it was measured while cooking"`
	Missing   string  `json:"missing,omitempty" enum:"weight,nutrition,product" doc:"Why its calories count as 0: nobody knows the weight of one piece or package, or the nutrition, or it is not linked to a product of the fridge"`
	Grams     float64 `json:"grams" doc:"What this person ate of it"`
	InDish    float64 `json:"in_dish" doc:"Grams in the whole dish. 0 when nobody knows the weight"`
	Macros
	Origin
	IsEstimated bool `json:"is_estimated,omitempty" doc:"The fridge does not have it, so its calories are estimated"`

	Taken float64 `json:"-"` // how many grams of the whole dish the fridge had
	Whole Macros  `json:"-"` // of the whole dish
	Own   bool    `json:"-"` // this person ate more or less of it than their portion has
}

// PartChange says how many grams of a part somebody ate.
type PartChange struct {
	ID    int64   `json:"id" doc:"Of the part"`
	Grams float64 `json:"grams" minimum:"0" maximum:"10000" doc:"0 when they did not eat it"`
}

// DishChange corrects what went into a dish.
type DishChange struct {
	Parts []PartAmount `json:"parts" minItems:"1" maxItems:"50" nullable:"false"`
}

// PartAmount is how much of something is in a dish.
type PartAmount struct {
	ID        int64   `json:"id,omitempty" doc:"Of the part that was different, or that something is missing about"`
	ProductID int64   `json:"product_id,omitempty" doc:"Instead of id, for something from the fridge that is missing in the dish. Together with the id of a part that is not linked to the fridge, it was this product"`
	Grams     float64 `json:"grams" minimum:"0" maximum:"10000" doc:"In the whole dish. 0 when it was not in there"`
}

// In returns the place of this part in a dish, or -1 when it is a product that is missing there.
func (a PartAmount) In(parts []DishPart) (int, error) {
	at := slices.IndexFunc(parts, func(p DishPart) bool {
		if a.ID != 0 {
			return p.ID == a.ID
		}
		return a.ProductID != 0 && p.ProductID != nil && *p.ProductID == a.ProductID
	})
	switch {
	case at >= 0 && a.ProductID != 0 && parts[at].ProductID != nil && *parts[at].ProductID != a.ProductID:
		return at, fmt.Errorf("%w: %s is another product. Set that one to 0 g, and add the right one with its product_id alone", ErrInvalid, parts[at].Name)
	case at < 0 && a.ID != 0:
		return at, fmt.Errorf("%w: this dish has no part with the id %d", ErrNotFound, a.ID)
	case at < 0 && a.ProductID == 0:
		return at, fmt.Errorf("%w: say which part was different", ErrInvalid)
	}
	return at, nil
}

// PartOf returns an amount that went into a dish as one of its parts.
func PartOf(u Used) DishPart {
	part := DishPart{ProductID: u.ProductID, Name: u.Name, InDish: u.Grams, Whole: u.Macros, Origin: u.Origin, IsEstimated: u.IsEstimated}
	if u.Source == SourceShopping {
		part.Missing = MissingNutrition
	}
	return part
}

// Parts are the ingredients of a recipe as the parts of a dish. What the app cannot calculate is there, too, and says what is missing. Only what the
// recipe has no amount of, such as salt "to taste", is not a part. Each product is there once, with its known amount first.
func (r Recipe) Parts(products []Product) []DishPart {
	known, unknown := []DishPart{}, []DishPart{}
	for _, i := range r.Ingredients {
		if i.Amount <= 0 {
			continue
		}
		part := i.part(products)
		if part.Missing == MissingWeight || part.Missing == MissingProduct {
			unknown = append(unknown, part)
			continue
		}
		if at := slices.IndexFunc(known, part.Same); at >= 0 { // butter for the dough and for the glaze
			same := &known[at]
			same.InDish, same.Whole, same.Amount = same.InDish+part.InDish, same.Whole.Plus(part.Whole), same.Amount+" + "+part.Amount
			continue
		}
		known = append(known, part)
	}
	return append(known, unknown...)
}

// Unknown are the parts that nobody can weigh, or that nobody knows.
func (r Recipe) Unknown(products []Product) []DishPart {
	return slices.DeleteFunc(r.Parts(products), func(p DishPart) bool { return p.Missing != MissingWeight && p.Missing != MissingProduct })
}

// Apart are the parts that the fridge does not give: the unknown ones, and what is estimated.
func (r Recipe) Apart(products []Product) []DishPart {
	return slices.DeleteFunc(r.Parts(products), func(p DishPart) bool { return !p.IsApart() })
}

// IsApart reports whether the fridge gives nothing of this part. A product that is gone from the fridge is something else: it was there.
func (p DishPart) IsApart() bool {
	return p.Missing == MissingWeight || p.Missing == MissingProduct || p.IsEstimated
}

func (i Ingredient) part(products []Product) DishPart {
	if used, ok := i.used(products); ok {
		part := PartOf(used)
		part.Amount = i.Quantity()
		return part
	}
	at := slices.IndexFunc(products, func(p Product) bool { return i.IsOf(p.ID) })
	if at < 0 {
		grams, _ := ProductDraft{}.Grams(i.Amount, i.Unit)
		return DishPart{Name: i.Name, Amount: i.Quantity(), InDish: grams, Missing: MissingProduct, Origin: Origin{Source: SourceShopping}}
	}
	p := products[at]
	return DishPart{ProductID: &p.ID, Name: p.Name, Amount: i.Quantity(), Missing: MissingWeight, Origin: Origin{Source: SourceShopping}}
}

// Suppose completes a part that nobody knows with what such food usually has. It returns false when that does not help.
func (p *DishPart) Suppose(e Estimate) bool {
	if p.Missing != MissingProduct && p.Missing != MissingNutrition || p.ProductID != nil {
		return false
	}
	grams, ok := p.Weight(e.Food())
	if !ok || grams <= 0 {
		return false
	}
	known := PartOf(e.Used(grams))
	p.InDish, p.Whole, p.Origin, p.IsEstimated, p.Missing = grams, known.Whole, known.Origin, true, ""
	return true
}

// About reports whether something is missing or only estimated about this part that a product of the fridge can say.
func (p DishPart) About(product Product) bool {
	if p.Missing == "" && !p.IsEstimated {
		return false
	}
	if p.ProductID != nil {
		return *p.ProductID == product.ID
	}
	return slices.ContainsFunc(append([]string{product.Name}, product.OtherNames...), func(name string) bool { return Fulfils(name, p.Name) })
}

// Weight is how many grams of a product this part is, when the app can calculate its amount by now.
func (p DishPart) Weight(product Product) (float64, bool) {
	if p.InDish > 0 {
		return p.InDish, true
	}
	number, unit, _ := strings.Cut(p.Amount, " ")
	amount, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return 0, false
	}
	return product.Grams(amount, unit)
}

// Learn completes a part with what the fridge knows about its product.
func (p *DishPart) Learn(product Product) {
	known := PartOf(product.Used(p.InDish))
	p.ProductID, p.Name, p.Whole, p.Origin, p.Missing, p.IsEstimated = known.ProductID, known.Name, known.Whole, known.Origin, known.Missing, false
	if p.InDish <= 0 {
		p.Missing = MissingWeight
	}
}

// eat says how many grams of the part somebody ate.
func (p *DishPart) eat(grams float64) {
	p.Grams, p.Macros = grams, Macros{}
	if p.InDish > 0 {
		p.Macros = p.Whole.Times(grams / p.InDish)
	}
}

// Serve gives this person a portion of a dish. Where they ate their own amount, that counts.
func (e *MacroEntry) Serve(portion float64, parts []DishPart) {
	e.Portion, e.Parts = portion, parts
	for i := range e.Parts {
		if p := &e.Parts[i]; p.Own {
			if p.eat(p.Grams); p.Grams == 0 {
				p.Missing = "" // whoever left the bun need not know what it weighs
			}
		} else {
			p.eat(p.InDish * portion)
		}
	}
	percent := portion * 100
	e.Percent, e.Amount = &percent, strconv.FormatFloat(hundredths(percent), 'f', -1, 64)+"%"
	e.Macros = Macros{}
	var blend Blend
	for _, p := range e.Parts {
		e.Macros = e.Plus(p.Macros)
		blend.Add(p.Kcal, p.Origin)
	}
	e.Origin = blend.Origin()
}

// ServeAgain is for another portion. Somebody who left half of the sauce leaves half of it again.
func (e *MacroEntry) ServeAgain(portion float64) {
	for i := range e.Parts {
		if e.Portion > 0 {
			e.Parts[i].Grams *= portion / e.Portion
		}
	}
	e.Serve(portion, e.Parts)
}

// Eat corrects what this person ate of some parts.
func (e *MacroEntry) Eat(changes []PartChange) error {
	if len(changes) == 0 {
		return nil
	}
	for _, c := range changes {
		at := slices.IndexFunc(e.Parts, func(p DishPart) bool { return p.ID == c.ID })
		if at < 0 {
			return fmt.Errorf("%w: %s has no part with the id %d", ErrNotFound, e.Name, c.ID)
		}
		if p := e.Parts[at]; p.InDish <= 0 && c.Grams > 0 {
			return fmt.Errorf("%w: %s. First correct the dish with the grams of all of it", ErrInvalid, p.why())
		}
		e.Parts[at].Own, e.Parts[at].Grams = true, c.Grams
	}
	e.Serve(e.Portion, e.Parts)
	return nil
}

// Correct changes how much of this part went into the dish, and makes the fridge follow. What each person ate of it changes in proportion.
func (p *DishPart) Correct(grams float64, stock *ProductDraft) {
	if stock != nil {
		moved := MacroEntry{Eaten: grams, Taken: p.Taken}
		moved.MoveStock(stock, p.InDish)
		p.Taken = moved.Taken
	}
	if p.InDish > 0 {
		p.Whole = p.Whole.Times(grams / p.InDish)
	}
	if p.Missing == "" {
		p.Amount = "" // it is no longer what the recipe said
	}
	p.InDish = grams
}
