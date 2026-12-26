package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"slices"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
)

const (
	photosAtOnce = 10 // in one question to Gemini, so that it sees the front and the back of a package together

	groceryRules = `These photos show groceries that a household has just bought. List every food or household product on them.
- Several photos can show the same product, for example its front and its nutrition table: list it once and use all of them.
- "photo" is the number of the photo that shows it best, starting with 0. "alone" is true when that photo shows no other product.
- Leave out the products under "recognised": other photos have already shown their barcode.
- "name" is the product name with the brand in brackets, as the packaging says it. Loose food has a simple name in %s, such as the one for tomatoes.
- "barcode" has the digits printed under the barcode, or the ones given for that photo. It is empty when you cannot read all of them.
- Give nutrition per 100 g or 100 ml, never per portion. Convert kJ to kcal if kcal is missing.
- When a photo shows the nutrition table (German "Nährwerte"), copy its values, and "basis" is "label".
  Otherwise estimate typical values for what you see, and "basis" is "estimate".
- "default_unit" is "ml" for liquids, "pcs" for food that people count, such as eggs, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".
` + confidenceRule

	matchRules = `A household has bought some products. Find out which entries of its fridge and its shopping list they are.
- "bought" is the number of the product.
- "fridge_id" is the fridge entry for the same thing, or 0. A general entry such as "Milk" fits "Frische Vollmilch 3,5 % (Weihenstephan)",
  also in another language. Something else, such as oat milk, or another brand does not fit.
- "list_ids" are the entries of the shopping list that the product covers. It is empty when there are none.
Leave out products that match nothing.`
)

// Groceries puts what was bought into the fridge, from photos.
type Groceries struct {
	scanner *Scanner
	fridge  *Fridge
	gemini  *gemini.Client
}

// NewGroceries returns a Groceries service. The client should use fast models and be patient, because it gets many photos.
func NewGroceries(scanner *Scanner, fridge *Fridge, g *gemini.Client) *Groceries {
	return &Groceries{scanner: scanner, fridge: fridge, gemini: g}
}

// grocery is a product that was recognised on a photo.
type grocery struct {
	domain.ScanResult
	picture image.Image // to show in the fridge
	list    []int64     // items of the shopping list that it covers
}

// PutAway recognises the products on photos and puts them into the fridge. A barcode is looked up in the fridge
// and in Open Food Facts. For the rest Gemini reads the nutrition table, or estimates when it sees none.
func (s *Groceries) PutAway(ctx context.Context, photos [][]byte) (domain.Groceries, error) {
	var done domain.Groceries
	for chunk := range slices.Chunk(photos, photosAtOnce) {
		found, err := s.recognise(ctx, chunk)
		if err != nil {
			return done, err
		}
		if err := s.match(ctx, found); err != nil {
			slog.WarnContext(ctx, "groceries were not compared with the fridge", "err", err) // names that are equal still match
		}
		for _, g := range found {
			if err := s.store(ctx, g, &done); err != nil {
				return done, err
			}
		}
	}
	return done, nil
}

type groceryPhoto struct {
	image.Image
	barcode string // that Open Food Facts does not know enough about
	name    string // from Open Food Facts
}

func (s *Groceries) recognise(ctx context.Context, photos [][]byte) ([]grocery, error) {
	var found []grocery
	var open []groceryPhoto
	for _, data := range photos {
		img, err := images.DecodePhoto(data)
		if err != nil {
			return nil, err
		}
		photo := groceryPhoto{Image: img, barcode: images.Barcode(img)}
		if photo.barcode != "" {
			result, err := s.scanner.byBarcode(ctx, photo.barcode)
			if err == nil && result.Source != domain.SourceShopping {
				found = append(found, grocery{ScanResult: result, picture: img})
				continue
			}
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				slog.WarnContext(ctx, "product lookup failed, asking Gemini", "err", err)
			}
			photo.name = result.Draft.Name
		}
		open = append(open, photo)
	}
	if len(open) == 0 {
		return found, nil
	}
	seen, err := s.look(ctx, open, found)
	return append(found, seen...), err
}

// look asks Gemini about the photos without a known barcode.
func (s *Groceries) look(ctx context.Context, photos []groceryPhoto, found []grocery) ([]grocery, error) {
	type note struct {
		Photo   int    `json:"photo"`
		Barcode string `json:"barcode"`
		Name    string `json:"name,omitempty"`
	}
	question := struct {
		Barcodes   []note   `json:"barcodes"`
		Recognised []string `json:"recognised"`
	}{Barcodes: []note{}, Recognised: []string{}}
	attachments := make([]gemini.Attachment, 0, len(photos))
	for i, photo := range photos {
		small, err := images.JPEG(photo, readable)
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, gemini.Attachment{MIME: "image/jpeg", Data: small})
		if photo.barcode != "" {
			question.Barcodes = append(question.Barcodes, note{i, photo.barcode, photo.name})
		}
	}
	for _, g := range found {
		question.Recognised = append(question.Recognised, g.Draft.Name)
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Products []struct {
			seenProduct
			Photo int  `json:"photo"`
			Alone bool `json:"alone"`
		} `json:"products"`
	}
	properties, required := productSchema()
	properties["photo"], properties["alone"] = map[string]any{"type": "integer"}, map[string]any{"type": "boolean"}
	schema := object(map[string]any{"products": list(object(properties, append(required, "photo", "alone")...))}, "products")
	language, err := s.scanner.settings.language(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.gemini.JSON(ctx, fmt.Sprintf(groceryRules, language), string(raw), schema, &answer, attachments...); err != nil {
		return nil, err
	}
	var seen []grocery
	for _, p := range answer.Products {
		g := grocery{ScanResult: p.result()}
		if g.Draft.Name == "" {
			continue
		}
		if p.Alone && p.Photo >= 0 && p.Photo < len(photos) {
			g.picture = photos[p.Photo]
		}
		given := slices.ContainsFunc(photos, func(photo groceryPhoto) bool { return photo.barcode == g.Draft.Barcode })
		switch {
		case g.Draft.Barcode == "" || given:
		case !validBarcode(g.Draft.Barcode): // a digit that was read wrongly would lead to another product
			g.Draft.Barcode = ""
		default: // too blurry for the decoder, but Gemini could read the digits
			if result, err := s.scanner.byBarcode(ctx, g.Draft.Barcode); err == nil && result.Source != domain.SourceShopping {
				g.ScanResult = result
			}
		}
		seen = append(seen, g)
	}
	return seen, nil
}

// match connects the groceries with what the fridge and the shopping list call them.
func (s *Groceries) match(ctx context.Context, found []grocery) error {
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return err
	}
	items, err := s.fridge.ShoppingList(ctx)
	if err != nil {
		return err
	}
	items = slices.DeleteFunc(items, func(i domain.ShoppingItem) bool { return i.IsBought })
	if len(found) == 0 || len(products)+len(items) == 0 {
		return nil
	}
	type entry struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	var question struct {
		Bought []entry `json:"bought"`
		Fridge []entry `json:"fridge"`
		List   []entry `json:"list"`
	}
	for i, g := range found {
		question.Bought = append(question.Bought, entry{int64(i), g.Draft.Name})
	}
	for _, p := range products {
		question.Fridge = append(question.Fridge, entry{p.ID, p.Name})
	}
	for _, i := range items {
		question.List = append(question.List, entry{i.ID, i.Name})
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return err
	}
	var answer struct {
		Matches []struct {
			Bought   int     `json:"bought"`
			FridgeID int64   `json:"fridge_id"`
			ListIDs  []int64 `json:"list_ids"`
		} `json:"matches"`
	}
	integer := map[string]any{"type": "integer"}
	schema := object(map[string]any{"matches": list(object(map[string]any{
		"bought": integer, "fridge_id": integer, "list_ids": list(integer),
	}, "bought", "fridge_id", "list_ids"))}, "matches")
	if err := s.gemini.JSON(ctx, matchRules, string(raw), schema, &answer); err != nil {
		return err
	}
	for _, m := range answer.Matches {
		if m.Bought < 0 || m.Bought >= len(found) {
			continue
		}
		g := &found[m.Bought]
		if at := slices.IndexFunc(products, func(p domain.Product) bool { return p.ID == m.FridgeID }); at >= 0 && g.ProductID == 0 {
			// The fridge entry stays another product when its barcode says so.
			if code := products[at].Barcode; code == "" || g.Draft.Barcode == "" || code == g.Draft.Barcode {
				g.ProductID = m.FridgeID
			}
		}
		for _, id := range m.ListIDs { // Gemini only suggests: ids that do not exist are dropped
			if slices.ContainsFunc(items, func(i domain.ShoppingItem) bool { return i.ID == id }) {
				g.list = append(g.list, id)
			}
		}
	}
	return nil
}

// store puts one product into the fridge and adds it to the report.
func (s *Groceries) store(ctx context.Context, g grocery, done *domain.Groceries) error {
	if g.ProductID == 0 {
		products, err := s.fridge.Products(ctx)
		if err != nil {
			return err
		}
		// The barcode first: Gemini may read another name than the one that belongs to it here.
		at := slices.IndexFunc(products, func(p domain.Product) bool { return p.Barcode != "" && p.Barcode == g.Draft.Barcode })
		if at >= 0 {
			g.ProductID = products[at].ID
		} else if p := findProduct(products, g.Draft.Name); p != nil {
			g.ProductID = p.ID
		}
	}
	var product domain.Product
	var err error
	if g.ProductID == 0 {
		product, err = s.add(ctx, g)
	} else {
		product, err = s.refill(ctx, g)
	}
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(done.Products, func(p domain.Product) bool { return p.ID == product.ID }) {
		done.Products = append(done.Products, product)
	}
	names, err := s.fridge.buyAs(ctx, product.ID, g.list...)
	done.Bought = append(done.Bought, names...)
	return err
}

func (s *Groceries) add(ctx context.Context, g grocery) (domain.Product, error) {
	draft := g.Draft
	draft.StockStatus = domain.StockHave
	if draft.Image == "" {
		draft.Image = s.picture(ctx, g)
	}
	product, err := s.fridge.AddProduct(ctx, draft, g.Origin)
	if errors.Is(err, domain.ErrInvalid) { // impossible values: keep the product, and somebody can enter the nutrition
		draft.Kcal, draft.Protein, draft.Fat, draft.Carbs = 0, 0, 0, 0
		draft.DefaultUnit, draft.GramsPerPiece = "g", nil
		return s.fridge.AddProduct(ctx, draft, domain.Origin{Source: domain.SourceShopping})
	}
	return product, err
}

// refill restocks a product that the fridge knows, and improves what is known about it. The name stays, because
// recipes use it, and nothing replaces what a person has typed.
func (s *Groceries) refill(ctx context.Context, g grocery) (domain.Product, error) {
	product, err := s.fridge.Product(ctx, g.ProductID)
	if err != nil {
		return product, err
	}
	draft, origin := product.ProductDraft, product.Origin
	draft.StockStatus = domain.StockHave
	if draft.Barcode == "" {
		draft.Barcode = g.Draft.Barcode
	}
	if g.better(product) {
		draft.Kcal, draft.Protein, draft.Fat, draft.Carbs = g.Draft.Kcal, g.Draft.Protein, g.Draft.Fat, g.Draft.Carbs
		draft.DefaultUnit, draft.GramsPerPiece = g.Draft.DefaultUnit, g.Draft.GramsPerPiece
		origin = g.Origin
	}
	switch {
	case draft.Image != "":
		s.scanner.uploads.Remove(ctx, g.Draft.Image) // the picture from Open Food Facts is not needed
	case g.Draft.Image != "":
		draft.Image = g.Draft.Image
	default:
		draft.Image = s.picture(ctx, g)
	}
	err = s.fridge.UpdateProduct(ctx, product.ID, draft, origin)
	if errors.Is(err, domain.ErrInvalid) || errors.Is(err, domain.ErrConflict) {
		err = s.fridge.SetStock(ctx, product.ID, domain.StockHave)
	}
	if err != nil {
		return product, err
	}
	return s.fridge.Product(ctx, product.ID)
}

// better reports whether the photo tells more about the nutrition than the fridge knows.
func (g grocery) better(than domain.Product) bool {
	switch {
	case g.Source == domain.SourceShopping || than.Source == domain.SourceManual:
		return false
	case !than.HasNutrition() || than.Confidence == nil:
		return true
	}
	return g.Confidence != nil && *g.Confidence > *than.Confidence
}

// picture saves the photo of a product. A fridge without a picture is better than no fridge.
func (s *Groceries) picture(ctx context.Context, g grocery) string {
	if g.picture == nil {
		return ""
	}
	name, err := s.scanner.uploads.saveImage(g.picture)
	if err != nil {
		slog.WarnContext(ctx, "saving a product picture failed", "err", err)
	}
	return name
}

// validBarcode checks the last digit of an EAN or UPC barcode, which is a checksum.
func validBarcode(digits string) bool {
	if !barcodePattern.MatchString(digits) {
		return false
	}
	sum := 0
	for i := range len(digits) { // from the right, every second digit counts three times
		digit := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			digit *= 3
		}
		sum += digit
	}
	return sum%10 == 0
}
