package domain

import (
	"cmp"
	"fmt"
	"time"
)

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
	InPackages    bool     `json:"in_packages,omitempty" doc:"People count in packages how much is at home. The quantity is still in default_unit"`
	Image         string   `json:"image,omitempty" pattern:"^[0-9a-f]{32}\\.jpg$" doc:"Name of an uploaded picture"`
}

// PhotoFit says how good a photo is as the main picture of a product.
type PhotoFit int

// The app only replaces a main picture that fits less than a new one.
const (
	PhotoOfMore  PhotoFit = iota // it shows other products as well, so it is never the main picture unless a person wants that
	PhotoOfSide                  // some side of the package, such as the one with the barcode: until there is a better one
	PhotoOfFront                 // the front, the picture of the database, or what a person has chosen: the app never replaces it
)

// ProductPhoto is one of the photos of a product.
type ProductPhoto struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name" doc:"Of the picture in /api/uploads"`
	IsMain      bool      `json:"is_main" doc:"The one that the fridge shows"`
	HasLarge    bool      `json:"has_large" doc:"There is a copy that is large enough to read a label"`
	AddedAt     time.Time `json:"added_at"`
	Fingerprint []byte    `json:"-"`
}

// ScanResult is a suggestion for a product. Nothing is saved until someone confirms it.
type ScanResult struct {
	ProductID   int64        `json:"product_id,omitempty" doc:"Set when the fridge already knows this product"`
	Draft       ProductDraft `json:"draft"`
	PackageName string       `json:"package_name,omitempty" doc:"What the package says, when the product has another name in the fridge. Save it with the product, and the next scan knows it"`
	AskPieces   bool         `json:"ask_pieces,omitempty" doc:"People count this food, but nobody knows how many pieces are in a package: ask them"`
	Photos      []string     `json:"photos,omitempty" doc:"Uploaded photos of the product. Save them with it"`
	Origin
	Counted bool `json:"-"` // people eat it by the piece
}

// Product is something the kitchen has, had or needs.
type Product struct {
	ID int64 `json:"id"`
	ProductDraft
	Origin
	Photos     int       `json:"photo_count" doc:"How many photos of it there are"`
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
	Products  []Product // in the fridge now
	Bought    []string  // checked off the shopping list
	Uncounted []string  // products of which nobody knows how many pieces are in a package
	Unsized   []Packages
	Doubtful  []string // probably only a part of another product, so they are not in the fridge
}

// Packages are several packages of a product, and nobody knows how much is in one.
type Packages struct {
	Name  string
	Count float64
}

// ProductChange corrects a product. What is missing stays as it was.
type ProductChange struct {
	Name          string   `json:"name,omitempty" maxLength:"120"`
	Barcode       string   `json:"barcode,omitempty" pattern:"^[0-9]{8,14}$"`
	Category      string   `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	StockStatus   string   `json:"stock_status,omitempty" enum:"have,low,out"`
	Quantity      *float64 `json:"quantity,omitempty" minimum:"0" maximum:"1000000" doc:"How much is at home now, in default_unit"`
	DefaultUnit   string   `json:"default_unit,omitempty" enum:"g,ml,pcs" doc:"The quantity and the package are converted"`
	Package       *float64 `json:"package_quantity,omitempty" exclusiveMinimum:"0" maximum:"1000000" doc:"What one package holds, in default_unit"`
	Pieces        *float64 `json:"pieces_per_package,omitempty" exclusiveMinimum:"0" maximum:"100000" doc:"How many pieces are in a package. With its size, the app knows what one weighs"`
	GramsPerPiece *float64 `json:"grams_per_piece,omitempty" minimum:"0.1" maximum:"10000"`
	Kcal          *float64 `json:"kcal_100g,omitempty" minimum:"0" maximum:"950"`
	Protein       *float64 `json:"protein_100g,omitempty" minimum:"0" maximum:"100"`
	Fat           *float64 `json:"fat_100g,omitempty" minimum:"0" maximum:"100"`
	Carbs         *float64 `json:"carbs_100g,omitempty" minimum:"0" maximum:"100"`
	Fiber         *float64 `json:"fiber_100g,omitempty" minimum:"0" maximum:"100"`
	Image         string   `json:"image,omitempty" pattern:"^[0-9a-f]{32}\\.jpg$" doc:"Name of an uploaded picture"`
	Source        string   `json:"source,omitempty" enum:"manual,off,label,estimate" default:"manual" doc:"Only of new nutrition values"`
	Confidence    *int     `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"Only of new nutrition values that nobody has typed"`
}

// Changed returns the product after a change. The origin stays with the values: another name says nothing about them.
func (p Product) Changed(c ProductChange) (ProductDraft, Origin, error) {
	d, origin := p.ProductDraft, p.Origin
	if c.DefaultUnit != "" && c.DefaultUnit != d.DefaultUnit {
		d.weigh(c)
		if !d.ChangeUnit(c.DefaultUnit) {
			return d, origin, fmt.Errorf("%w: say in grams_per_piece what one piece of %s weighs", ErrInvalid, d.Name)
		}
	}
	d.Name, d.Barcode = cmp.Or(c.Name, d.Name), cmp.Or(c.Barcode, d.Barcode)
	d.Category, d.Image = cmp.Or(c.Category, d.Category), cmp.Or(c.Image, d.Image)
	before := d
	d.Package, d.Pieces, d.GramsPerPiece = cmp.Or(c.Package, d.Package), cmp.Or(c.Pieces, d.Pieces), cmp.Or(c.GramsPerPiece, d.GramsPerPiece)
	d.SettlePackage(&before) // here, because it has to be compared in the new unit
	d.Report(c.StockStatus, c.Quantity)

	source := cmp.Or(c.Source, SourceManual)
	values := false
	for _, value := range []struct {
		now *float64
		is  *float64
	}{{&d.Kcal, c.Kcal}, {&d.Protein, c.Protein}, {&d.Fat, c.Fat}, {&d.Carbs, c.Carbs}} {
		if value.is != nil && (*value.is != *value.now || !p.HasNutrition()) { // 0 is news, too, as for water
			*value.now, values = *value.is, true
		}
	}
	if values {
		if origin = (Origin{Source: source, Confidence: c.Confidence}).Settled(); origin.Confidence == nil {
			return d, origin, fmt.Errorf("%w: values that nobody typed need a confidence from 0 to 100", ErrInvalid)
		}
	}
	if c.Fiber != nil && !equal(c.Fiber, d.Fiber) {
		d.Fiber, d.FiberSource = c.Fiber, source
	}
	return d, origin, nil
}

// weigh finds out what a piece weighs after a change, still in the unit from before: everything else is converted with that.
func (d *ProductDraft) weigh(c ProductChange) {
	before, pieces := *d, c.Pieces
	if c.DefaultUnit == inPieces {
		pieces = cmp.Or(pieces, c.Package)
	}
	d.Pieces, d.GramsPerPiece = cmp.Or(pieces, d.Pieces), cmp.Or(c.GramsPerPiece, d.GramsPerPiece)
	if d.DefaultUnit == inPieces && c.GramsPerPiece == nil && c.Package != nil && d.Pieces != nil { // its new size is in g
		d.GramsPerPiece = cmp.Or(quotient(*c.Package, *d.Pieces), d.GramsPerPiece)
	}
	d.SettlePackage(&before)
}

// Purchase says which product bought items restock. Without ProductID a new product is created.
type Purchase struct {
	ItemIDs   []int64 // several when, for example, two recipes need eggs
	ProductID *int64
	Product   ProductDraft
	Amount    *float64 // in the default unit of the product, nil when nobody knows
	Counted   bool     // the product has its new quantity already, for example from a photo
}
