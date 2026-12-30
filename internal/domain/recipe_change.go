package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// RecipeChange is what somebody changes about a recipe. What is missing stays as it was.
type RecipeChange struct {
	Title       string             `json:"title,omitempty" maxLength:"200"`
	Servings    int                `json:"servings,omitempty" minimum:"1" maximum:"50" doc:"Only this number, the amounts stay as they are"`
	EstTotalSec *int               `json:"est_total_sec,omitempty" minimum:"0"`
	Ingredients []IngredientChange `json:"ingredients,omitempty" maxItems:"100" doc:"Only the ingredients that change. All others stay"`
	Steps       []StepChange       `json:"steps,omitempty" maxItems:"50" doc:"Only the steps that change. All others stay"`
}

// IngredientChange adds, changes or removes one ingredient.
type IngredientChange struct {
	ID            int64    `json:"id,omitempty" doc:"Of the ingredient that changes. Without it, this is a new one"`
	Remove        bool     `json:"remove,omitempty"`
	ProductID     *int64   `json:"product_id,omitempty" doc:"The same thing in the fridge. Without it, the product with the same name"`
	Name          string   `json:"name,omitempty" maxLength:"120"`
	Amount        *float64 `json:"amount,omitempty" minimum:"0" doc:"All of it and not the difference. 0 means to taste"`
	Unit          string   `json:"unit,omitempty" enum:"g,ml,pcs,tbsp,tsp,pack"`
	StoreCategory string   `json:"store_category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
}

// StepChange adds, changes, moves or removes one step.
type StepChange struct {
	ID          int64   `json:"id,omitempty" doc:"Of the step that changes. Without it, this is a new one"`
	Remove      bool    `json:"remove,omitempty"`
	Place       int     `json:"place,omitempty" minimum:"1" maximum:"50" doc:"1 to be the first step. Without it, a new step is the last one, and any other stays where it is"`
	Title       string  `json:"title,omitempty" maxLength:"120"`
	Text        *string `json:"text,omitempty" maxLength:"2000"`
	EstTimerSec *int    `json:"est_timer_sec,omitempty" minimum:"0" maximum:"86400" doc:"0 when the step needs no timer"`
}

// Empty reports whether nothing changes.
func (c RecipeChange) Empty() bool {
	return c.Title == "" && c.Servings == 0 && c.EstTotalSec == nil && len(c.Ingredients) == 0 && len(c.Steps) == 0
}

// Changed returns the recipe after a change. New ingredients have no id yet.
func (r Recipe) Changed(c RecipeChange) (Recipe, error) {
	if r.IsDraft && len(c.Steps) > 0 {
		return r, fmt.Errorf("%w: an improvisation has no steps. Its recipe gets them, written from the notes", ErrInvalid)
	}
	r.Title, r.Servings = cmp.Or(strings.TrimSpace(c.Title), r.Title), cmp.Or(c.Servings, r.Servings)
	if c.EstTotalSec != nil {
		r.EstTotalSec = *c.EstTotalSec
	}
	r.Ingredients, r.Steps = slices.Clone(r.Ingredients), slices.Clone(r.Steps)
	for _, change := range c.Ingredients {
		if err := r.changeIngredient(change); err != nil {
			return r, err
		}
	}
	last := int64(0) // a new step in the place of an old one must not get its id, and with that its timer
	for _, s := range r.Steps {
		last = max(last, s.ID)
	}
	for _, change := range c.Steps {
		if change.ID == 0 {
			last++
		}
		if err := r.changeStep(change, last); err != nil {
			return r, err
		}
	}
	if len(r.Steps) == 0 && !r.IsDraft {
		return r, fmt.Errorf("%w: a recipe needs at least one step", ErrInvalid)
	}
	for i := range r.Steps {
		r.Steps[i].StepNum = i + 1
	}
	return r, nil
}

func (r *Recipe) changeIngredient(c IngredientChange) error {
	at := len(r.Ingredients)
	if c.ID != 0 {
		if at = slices.IndexFunc(r.Ingredients, func(i Ingredient) bool { return i.ID == c.ID }); at < 0 {
			return fmt.Errorf("%w: %s has no ingredient with the id %d", ErrNotFound, r.Title, c.ID)
		}
		if c.Remove {
			r.Ingredients = slices.Delete(r.Ingredients, at, at+1)
			return nil
		}
	} else {
		r.Ingredients = append(r.Ingredients, Ingredient{Unit: "g", StoreCategory: "other"})
	}
	i := &r.Ingredients[at]
	if name := strings.TrimSpace(c.Name); name != "" && name != i.Name {
		i.Name, i.ProductID = name, nil // another name can be another product
	}
	if i.Name == "" {
		return fmt.Errorf("%w: a new ingredient needs a name", ErrInvalid)
	}
	if c.ProductID != nil {
		i.ProductID = c.ProductID
	}
	if c.Amount != nil {
		i.Amount = *c.Amount
	}
	i.Unit, i.StoreCategory = cmp.Or(c.Unit, i.Unit), cmp.Or(c.StoreCategory, i.StoreCategory)
	return nil
}

func (r *Recipe) changeStep(c StepChange, newID int64) error {
	step, at := Step{}, len(r.Steps)
	if c.ID != 0 {
		if at = slices.IndexFunc(r.Steps, func(s Step) bool { return s.ID == c.ID }); at < 0 {
			return fmt.Errorf("%w: %s has no step with the id %d", ErrNotFound, r.Title, c.ID)
		}
		step = r.Steps[at]
		r.Steps = slices.Delete(r.Steps, at, at+1)
		if c.Remove {
			return nil
		}
	} else {
		step.ID = newID
	}
	if step.Title = cmp.Or(strings.TrimSpace(c.Title), step.Title); step.Title == "" {
		return fmt.Errorf("%w: a new step needs a title", ErrInvalid)
	}
	if c.Text != nil {
		step.Text = strings.TrimSpace(*c.Text)
	}
	if c.EstTimerSec != nil {
		step.EstTimerSec = *c.EstTimerSec
	}
	if c.Place > 0 {
		at = min(c.Place-1, len(r.Steps))
	}
	r.Steps = slices.Insert(r.Steps, at, step)
	return nil
}
