package domain

import (
	"fmt"
	"slices"
	"strconv"
)

// DishPart is something that went into a dish, and how much of it one person ate.
type DishPart struct {
	ID        int64   `json:"id"`
	ProductID *int64  `json:"product_id,omitempty"`
	Name      string  `json:"name"`
	Grams     float64 `json:"grams" doc:"What this person ate of it"`
	InDish    float64 `json:"in_dish" doc:"Grams in the whole dish"`
	Macros
	Origin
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
	ID        int64   `json:"id,omitempty" doc:"Of the part that was different"`
	ProductID int64   `json:"product_id,omitempty" doc:"Instead of id, for something from the fridge that is missing in the dish"`
	Grams     float64 `json:"grams" minimum:"0" maximum:"10000" doc:"In the whole dish. 0 when it was not in there"`
}

// In returns the place of this part in a dish, or -1 when it is a product that is missing there.
func (a PartAmount) In(parts []DishPart) (int, error) {
	at := slices.IndexFunc(parts, func(p DishPart) bool {
		return a.ID != 0 && p.ID == a.ID || a.ProductID != 0 && p.ProductID != nil && *p.ProductID == a.ProductID
	})
	switch {
	case at < 0 && a.ID != 0:
		return at, fmt.Errorf("%w: this dish has no part with the id %d", ErrNotFound, a.ID)
	case at < 0 && a.ProductID == 0:
		return at, fmt.Errorf("%w: say which part was different", ErrInvalid)
	}
	return at, nil
}

// PartOf returns an amount that went into a dish as one of its parts.
func PartOf(u Used) DishPart {
	return DishPart{ProductID: u.ProductID, Name: u.Name, InDish: u.Grams, Whole: u.Macros, Origin: u.Origin}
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
			p.eat(p.Grams)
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
	p.InDish = grams
}
