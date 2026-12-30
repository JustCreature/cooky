package domain

import "time"

// Stock levels. They are always known, the exact quantity only sometimes.
const (
	StockHave = "have"
	StockLow  = "low"
	StockOut  = "out"
)

// ProductDraft is what people can enter about a product. Nutrition is per 100 g or 100 ml.
type ProductDraft struct {
	Barcode       string   `json:"barcode,omitempty" pattern:"^[0-9]{8,14}$"`
	Name          string   `json:"name" minLength:"1" maxLength:"120"`
	Category      string   `json:"category" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	StockStatus   string   `json:"stock_status" enum:"have,low,out"`
	DefaultUnit   string   `json:"default_unit" enum:"g,ml,pcs"`
	GramsPerPiece *float64 `json:"grams_per_piece,omitempty" minimum:"0.1" maximum:"10000" doc:"What one piece weighs, in g, or in ml. Any product can have it, and it is required when default_unit is pcs"`
	Kcal          float64  `json:"kcal_100g" minimum:"0" maximum:"950"`
	Protein       float64  `json:"protein_100g" minimum:"0" maximum:"100"`
	Fat           float64  `json:"fat_100g" minimum:"0" maximum:"100"`
	Carbs         float64  `json:"carbs_100g" minimum:"0" maximum:"100"`
	Fiber         *float64 `json:"fiber_100g,omitempty" minimum:"0" maximum:"100" doc:"Missing when nobody knows it"`
	FiberSource   string   `json:"fiber_source,omitempty" enum:"manual,off,label,estimate" doc:"Where fiber_100g comes from: typed, Open Food Facts, a nutrition table, or estimated"`
	Quantity      *float64 `json:"quantity,omitempty" minimum:"0" maximum:"1000000" doc:"How much is at home, in default_unit. Missing when nobody knows; 0 means out"`
	Package       *float64 `json:"package_quantity,omitempty" exclusiveMinimum:"0" maximum:"1000000" doc:"What one package holds, in default_unit. Buying the product again adds it"`
	Pieces        *float64 `json:"pieces_per_package,omitempty" exclusiveMinimum:"0" maximum:"100000" doc:"How many pieces are in a package. Of package_quantity, this and grams_per_piece, two give the third: 400 g and 4 pieces are 100 g each"`
	Image         string   `json:"image,omitempty" pattern:"^[0-9a-f]{32}\\.jpg$" doc:"Name of an uploaded picture"`
}

// ScanResult is a suggestion for a product. Nothing is saved until someone confirms it.
type ScanResult struct {
	ProductID   int64        `json:"product_id,omitempty" doc:"Set when the fridge already knows this product"`
	Draft       ProductDraft `json:"draft"`
	PackageName string       `json:"package_name,omitempty" doc:"What the package says, when the product has another name in the fridge. Save it with the product, and the next scan knows it"`
	Origin
}

// Product is something the kitchen has, had or needs.
type Product struct {
	ID int64 `json:"id"`
	ProductDraft
	Origin
	Info       string    `json:"additional_info,omitempty" doc:"What it is in the language of the kitchen, and other words for it. Only for finding it, never shown"`
	UpdatedAt  time.Time `json:"updated_at"`
	OtherNames []string  `json:"-"` // in lower case, from earlier purchases
}

// HasNutrition reports whether the nutrition is known. 0 kcal is then a fact, as for water.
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

// Groceries says what photos of a purchase have changed.
type Groceries struct {
	Products []Product // in the fridge now
	Bought   []string  // checked off the shopping list
}

// Purchase says which product bought items restock. Without ProductID a new product is created.
type Purchase struct {
	ItemIDs   []int64 // several when, for example, two recipes need eggs
	ProductID *int64
	Product   ProductDraft
	Amount    *float64 // in the default unit of the product, nil when nobody knows
	Counted   bool     // the product has its new quantity already, for example from a photo
}
