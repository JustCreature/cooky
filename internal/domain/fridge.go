package domain

import "time"

// Stock levels. Exact amounts are only recorded while cooking.
const (
	StockHave = "have"
	StockLow  = "low"
	StockOut  = "out"
)

// Product sources.
const (
	SourceManual   = "manual"
	SourceShopping = "shopping" // bought from the shopping list, nutrition not known yet
	SourceFacts    = "off"      // Open Food Facts
	SourceGemini   = "gemini"
)

// ProductDraft is what people can enter about a product. Nutrition is per 100 g or 100 ml.
type ProductDraft struct {
	Barcode       string   `json:"barcode,omitempty" pattern:"^[0-9]{8,14}$"`
	Name          string   `json:"name" minLength:"1" maxLength:"120"`
	Category      string   `json:"category" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	StockStatus   string   `json:"stock_status" enum:"have,low,out"`
	DefaultUnit   string   `json:"default_unit" enum:"g,ml,pcs"`
	GramsPerPiece *float64 `json:"grams_per_piece,omitempty" minimum:"0.1" maximum:"10000" doc:"Required when default_unit is pcs"`
	Kcal          float64  `json:"kcal_100g" minimum:"0" maximum:"950"`
	Protein       float64  `json:"protein_100g" minimum:"0" maximum:"100"`
	Fat           float64  `json:"fat_100g" minimum:"0" maximum:"100"`
	Carbs         float64  `json:"carbs_100g" minimum:"0" maximum:"100"`
	Image         string   `json:"image,omitempty" pattern:"^[0-9a-f]{32}\\.jpg$" doc:"Name of an uploaded picture"`
}

// HasNutrition reports whether anything is known about the nutrition.
func (d ProductDraft) HasNutrition() bool { return d.Kcal+d.Protein+d.Fat+d.Carbs > 0 }

// ScanResult is a suggestion for a product. Nothing is saved until someone confirms it.
type ScanResult struct {
	ProductID int64        `json:"product_id,omitempty" doc:"Set when the fridge already knows this product"`
	Draft     ProductDraft `json:"draft"`
	Source    string       `json:"source" enum:"manual,shopping,off,gemini"`
}

// Product is something the kitchen has, had or needs.
type Product struct {
	ID int64 `json:"id"`
	ProductDraft
	Source    string    `json:"source" enum:"manual,shopping,off,gemini"`
	UpdatedAt time.Time `json:"updated_at"`
}

// HasNutrition reports whether the nutrition is known. Unlike in a draft, 0 kcal is then a fact, as for water:
// someone has checked every product except those that came from the shopping list.
func (p Product) HasNutrition() bool { return p.Source != "" && p.Source != SourceShopping }

// ShoppingItem is something to buy.
type ShoppingItem struct {
	ID            int64  `json:"id"`
	RecipeID      *int64 `json:"recipe_id,omitempty"`
	RecipeTitle   string `json:"recipe_title,omitempty"`
	ProductID     *int64 `json:"product_id,omitempty"`
	Name          string `json:"name"`
	Quantity      string `json:"quantity,omitempty" example:"200 g"`
	StoreCategory string `json:"store_category" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	IsBought      bool   `json:"is_bought"`
}

// Purchase says which product bought items restock. Without ProductID a new product is created.
type Purchase struct {
	ItemIDs   []int64 // several when, for example, two recipes need eggs
	ProductID *int64
	Product   ProductDraft
}
