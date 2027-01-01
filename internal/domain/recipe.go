package domain

import (
	"math"
	"strconv"
)

// RecipeSummary is what the recipe list shows.
type RecipeSummary struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	IsPlanned     bool   `json:"is_planned" doc:"Somebody wants to cook it, so what is missing is on the shopping list"`
	IsCooked      bool   `json:"is_cooked" doc:"It was cooked at least once"`
	IsFavorite    bool   `json:"is_favorite"`
	IsDraft       bool   `json:"is_draft,omitempty" doc:"The name and the ingredients of an improvisation, which is at /api/improvisations with the same id"`
	IsLocked      bool   `json:"is_locked" doc:"Nobody can change or delete it before a person has opened the lock on the screen"`
	Servings      int    `json:"servings"`
	EstTotalSec   int    `json:"est_total_sec"`
	LastActualSec *int   `json:"last_actual_sec,omitempty" doc:"How long it took last time"`
	HasNutrition  bool   `json:"has_nutrition" doc:"The calories of at least one ingredient are known or estimated"`
	FromFridge    bool   `json:"from_fridge" doc:"Every ingredient is at home"`
}

// Recipe is a complete recipe.
type Recipe struct {
	RecipeSummary
	SourceURL   string       `json:"source_url,omitempty"`
	SourceType  string       `json:"source_type,omitempty"`
	Steps       []Step       `json:"steps" nullable:"false"`
	Ingredients []Ingredient `json:"ingredients" nullable:"false"`
	Nutrition   Nutrition    `json:"nutrition" doc:"Of the whole dish, calculated from the products of the fridge, and estimated for what is not in there"`
	CanUndo     bool         `json:"can_undo" doc:"Somebody has changed it, and that can be taken back"`
	CanRedo     bool         `json:"can_redo" doc:"What was taken back last can be brought again, because nobody has changed it since"`
}

// Step is one cooking step.
type Step struct {
	ID          int64  `json:"id,omitempty" readOnly:"true"`
	StepNum     int    `json:"step_num" readOnly:"true"`
	Title       string `json:"title" minLength:"1" maxLength:"120"`
	Text        string `json:"text" maxLength:"2000"`
	EstTimerSec int    `json:"est_timer_sec" minimum:"0" maximum:"86400" doc:"0 when the step needs no timer"`
}

// Ingredient is one line of the ingredient list.
type Ingredient struct {
	ID            int64   `json:"id,omitempty" readOnly:"true"`
	ProductID     *int64  `json:"product_id,omitempty" doc:"The same thing in the fridge. Without it, the product with the same name"`
	Name          string  `json:"name" minLength:"1" maxLength:"120"`
	Amount        float64 `json:"amount" minimum:"0"`
	Unit          string  `json:"unit" enum:"g,ml,pcs,tbsp,tsp,pack"`
	StoreCategory string  `json:"store_category" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	IsEstimated   bool    `json:"is_estimated,omitempty" readOnly:"true" doc:"The fridge does not have it, so its calories are estimated"`

	Estimate *Estimate `json:"-"` // nil when nobody has looked yet
}

// Quantity is the amount as text, such as "200 g". It is empty for "to taste".
func (i Ingredient) Quantity() string {
	if i.Amount == 0 {
		return ""
	}
	return strconv.FormatFloat(i.Amount, 'f', -1, 64) + " " + i.Unit
}

// IsOf reports whether this ingredient is a product of the fridge.
func (i Ingredient) IsOf(productID int64) bool {
	return i.ProductID != nil && *i.ProductID == productID
}

// Tenths rounds an amount as people write it into a recipe.
func Tenths(amount float64) float64 { return math.Round(amount*10) / 10 }

// RecipeDraft is the content of a new recipe.
type RecipeDraft struct {
	Title       string       `json:"title" minLength:"1" maxLength:"200"`
	Servings    int          `json:"servings" minimum:"1" maximum:"50"`
	EstTotalSec int          `json:"est_total_sec" minimum:"0"`
	Steps       []Step       `json:"steps" minItems:"1" maxItems:"50" nullable:"false"`
	Ingredients []Ingredient `json:"ingredients" maxItems:"100" nullable:"false"`
	SourceURL   string       `json:"source_url,omitempty" maxLength:"2000"`
	SourceType  string       `json:"source_type,omitempty" enum:"telegram,youtube,instagram,manual"`
}
