package domain

import (
	"slices"
	"strings"
)

// Estimate is what food usually has that the fridge does not know. Every ingredient has calories with it, and people can trust a sum.
type Estimate struct {
	Name       string
	Kcal       float64 // of 100 g or 100 ml, like the next four
	Protein    float64
	Fat        float64
	Carbs      float64
	Fiber      float64
	Piece      float64 // grams. 0 when nobody counts this food
	Package    float64
	Confidence int
}

// Food returns an estimate like a product that the fridge has never seen.
func (e Estimate) Food() Product {
	d := ProductDraft{
		Name: e.Name, DefaultUnit: "g", Kcal: e.Kcal, Protein: e.Protein, Fat: e.Fat, Carbs: e.Carbs, Fiber: &e.Fiber, FiberSource: SourceEstimate,
	}
	if e.Piece > 0 {
		d.GramsPerPiece = &e.Piece
	}
	if e.Package > 0 {
		d.Package = &e.Package
	}
	return Product{ProductDraft: d, Origin: Origin{Source: SourceEstimate, Confidence: &e.Confidence}}
}

// Used is some grams of this food in a dish.
func (e Estimate) Used(grams float64) Used {
	food := e.Food()
	return Used{Name: e.Name, Grams: grams, Macros: food.In(grams), Origin: food.Origin, IsEstimated: true}
}

// weigh is how many grams of a product an ingredient needs. What a piece or a package weighs can be an estimate.
func (i Ingredient) weigh(p Product) (float64, bool) {
	grams, ok := p.Grams(i.Amount, i.Unit)
	if !ok && i.Estimate != nil {
		grams, ok = i.Estimate.Food().Grams(i.Amount, i.Unit)
	}
	return grams, ok
}

// used is what this ingredient puts into a dish, or false when nobody can calculate that.
func (i Ingredient) used(products []Product) (Used, bool) {
	if i.Amount <= 0 { // "to taste"
		return Used{}, false
	}
	if at := slices.IndexFunc(products, func(p Product) bool { return i.IsOf(p.ID) }); at >= 0 {
		grams, ok := i.weigh(products[at])
		return products[at].Used(grams), ok
	}
	if i.Estimate == nil {
		return Used{}, false
	}
	grams, ok := i.Estimate.Food().Grams(i.Amount, i.Unit)
	u := i.Estimate.Used(grams)
	u.Name = i.Name
	return u, ok
}

// Uses is what a recipe puts into the dish, as far as somebody can calculate it. The same food is there once.
func (r Recipe) Uses(products []Product) []Used {
	var all []Used
	for _, i := range r.Ingredients {
		u, ok := i.used(products)
		if !ok || u.Grams <= 0 {
			continue
		}
		if at := slices.IndexFunc(all, u.Same); at >= 0 { // butter for the dough and for the glaze
			all[at] = u.Of(all[at].Grams + u.Grams)
			continue
		}
		all = append(all, u)
	}
	return all
}

// IsNamed reports whether an ingredient that is not in the fridge is this food.
func (i Ingredient) IsNamed(u Used) bool {
	return i.ProductID == nil && u.ProductID == nil && strings.EqualFold(i.Name, u.Name)
}

// Scaled is what has to change so that a recipe needs so many times as much of something that is not in the fridge.
func (r Recipe) Scaled(name string, times float64) (changes []IngredientChange) {
	for _, i := range r.Ingredients {
		if amount := Tenths(i.Amount * times); i.IsNamed(Used{Name: name}) && amount != i.Amount {
			changes = append(changes, IngredientChange{ID: i.ID, Amount: &amount})
		}
	}
	return changes
}

// Same reports whether two amounts are of the same food.
func (u Used) Same(other Used) bool {
	if u.ProductID == nil || other.ProductID == nil {
		return u.ProductID == other.ProductID && strings.EqualFold(u.Name, other.Name)
	}
	return *u.ProductID == *other.ProductID
}

// Of is another amount of the same food.
func (u Used) Of(grams float64) Used {
	if u.Grams > 0 {
		u.Macros = u.Times(grams / u.Grams)
	}
	u.Grams = grams
	return u
}

// gramsOf is how much of some food is among these.
func gramsOf(all []Used, food Used) (grams float64) {
	for _, u := range all {
		if u.Same(food) {
			grams += u.Grams
		}
	}
	return grams
}
