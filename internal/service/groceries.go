package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"slices"
	"strings"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/journal"
)

const (
	photosAtOnce = 10 // in one question to Gemini, so that it sees the front and the back of a package together

	groceryRules = `These photos show groceries that a household has just bought. List every food or household product on them.
- Several photos can show the same product, for example its front and its nutrition table: list it once and use all of them.
- "photo" is the number of the photo that shows it best, starting with 0. "alone" is true when that photo shows no other product.
- Leave out the products under "recognised": other photos have already shown their barcode. Only when a photo shows the front of such a package,
  and no other product, it belongs into "pictures", with the "number" of the product and of the "photo".
- "name" is the product name with the brand in brackets, as the packaging says it. Loose food has a simple name in %s, such as the one for tomatoes.
- "barcode" has the digits printed under the barcode, or the ones given for that photo. It is empty when you cannot read all of them.
- Give nutrition per 100 g or 100 ml, never per portion. Convert kJ to kcal if kcal is missing.
- When a photo shows the nutrition table (German "Nährwerte"), copy its values, and "basis" is "label".
  Otherwise estimate typical values for what you see, and "basis" is "estimate".
- "default_unit" is "ml" for liquids, "pcs" for food that people count, such as eggs, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".
` + packageRule + `- "quantity" is how much of it was bought, in default_unit: what one package holds, times the packages on the photos. Two photos of
  the same package count once. For loose food, count the pieces or estimate the weight. It is 0 when you cannot tell.
` + confidenceRule
)

// Groceries puts what was bought into the fridge, from photos.
type Groceries struct {
	scanner *Scanner
	fridge  *Fridge
	gemini  *gemini.Client
	matcher *Matcher
}

// NewGroceries returns a Groceries service. The client should be patient, because it gets many photos.
func NewGroceries(scanner *Scanner, fridge *Fridge, matcher *Matcher, g *gemini.Client) *Groceries {
	return &Groceries{scanner: scanner, fridge: fridge, gemini: g, matcher: matcher}
}

// grocery is a product that was recognised on a photo.
type grocery struct {
	domain.ScanResult
	picture image.Image     // to show in the fridge
	known   *domain.Product // what it is in the fridge
	list    []int64         // items of the shopping list that it covers
}

// PutAway recognises the products on photos and puts them into the fridge. A barcode is looked up in the fridge
// and in Open Food Facts. For the rest Gemini reads the nutrition table, or estimates when it sees none.
func (s *Groceries) PutAway(ctx context.Context, photos [][]byte) (domain.Groceries, error) {
	var done domain.Groceries
	var found []grocery
	for chunk := range slices.Chunk(photos, photosAtOnce) {
		seen, err := s.recognise(ctx, chunk)
		if err != nil { // nothing is stored yet, so sending the photos again does not count them twice
			return done, err
		}
		found = append(found, seen...)
	}
	if err := s.match(ctx, found); err != nil {
		slog.WarnContext(ctx, "groceries were not compared with the fridge", "err", err) // names that are equal still match
	}
	for _, g := range found {
		if err := s.store(ctx, g, &done); err != nil {
			return done, err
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
		journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, data), "barcode", photo.barcode)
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
	seen = slices.DeleteFunc(seen, func(g grocery) bool { // the label of a package whose barcode is on another photo
		at := slices.IndexFunc(found, func(f grocery) bool {
			return sameWords(f.Draft.Name, g.Draft.Name) && (g.Draft.Barcode == "" || g.Draft.Barcode == f.Draft.Barcode)
		})
		if at < 0 {
			return false
		}
		if known := &found[at].Draft; known.Package == nil { // the label can say what the database does not know
			known.Package = inUnitOf(*known, g.Draft, g.Draft.Package)
		}
		return true
	})
	return append(found, seen...), err
}

// sameWords compares names without the order of their words: "Choc & Choc (Milka)" is "Milka Choc & Choc".
func sameWords(a, b string) bool {
	words := func(name string) []string {
		list := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		slices.Sort(list)
		return list
	}
	return slices.Equal(words(a), words(b))
}

// look asks Gemini about the photos without a known barcode.
func (s *Groceries) look(ctx context.Context, photos []groceryPhoto, found []grocery) ([]grocery, error) {
	type note struct {
		Photo   int    `json:"photo"`
		Barcode string `json:"barcode"`
		Name    string `json:"name,omitempty"`
	}
	type product struct {
		Number int    `json:"number"`
		Name   string `json:"name"`
	}
	question := struct {
		Barcodes   []note    `json:"barcodes"`
		Recognised []product `json:"recognised"`
	}{Barcodes: []note{}, Recognised: []product{}}
	attachments := make([]gemini.Attachment, 0, len(photos))
	for i, photo := range photos {
		small, err := images.JPEG(photo.Image, readable)
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, gemini.Attachment{MIME: "image/jpeg", Data: small})
		if photo.barcode != "" {
			question.Barcodes = append(question.Barcodes, note{i, photo.barcode, photo.name})
		}
	}
	for i, g := range found {
		question.Recognised = append(question.Recognised, product{i, g.Draft.Name})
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
		Pictures []struct{ Number, Photo int } `json:"pictures"`
	}
	properties, required := productSchema()
	properties["photo"], properties["alone"] = map[string]any{"type": "integer"}, map[string]any{"type": "boolean"}
	properties["quantity"] = map[string]any{"type": "number"}
	number := map[string]any{"type": "integer"}
	schema := object(map[string]any{
		"products": list(object(properties, append(required, "photo", "alone", "quantity")...)),
		"pictures": list(object(map[string]any{"number": number, "photo": number}, "number", "photo")),
	}, "products", "pictures")
	language, err := s.scanner.settings.language(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.gemini.JSON(ctx, fmt.Sprintf(groceryRules, language), string(raw), schema, &answer, attachments...); err != nil {
		return nil, err
	}
	for _, p := range answer.Pictures { // nicer than the side with the barcode
		if p.Number >= 0 && p.Number < len(found) && p.Photo >= 0 && p.Photo < len(photos) {
			found[p.Number].picture = photos[p.Photo].Image
		}
	}
	var seen []grocery
	for _, p := range answer.Products {
		g := grocery{ScanResult: p.result()}
		if g.Draft.Name == "" {
			continue
		}
		if p.Alone && p.Photo >= 0 && p.Photo < len(photos) {
			g.picture = photos[p.Photo].Image
		}
		given := slices.ContainsFunc(photos, func(photo groceryPhoto) bool { return photo.barcode == g.Draft.Barcode })
		switch {
		case g.Draft.Barcode == "" || given:
		case !validBarcode(g.Draft.Barcode): // a digit that was read wrongly would lead to another product
			g.Draft.Barcode = ""
		default: // too blurry for the decoder, but Gemini could read the digits
			if result, err := s.scanner.byBarcode(ctx, g.Draft.Barcode); err == nil && result.Source != domain.SourceShopping {
				g.ScanResult = withAmounts(result, g.ScanResult)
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
	bought := make([]purchase, len(found))
	for i, g := range found {
		bought[i] = purchase{g.Draft.Name, g.Draft.Barcode}
	}
	matches, err := s.matcher.match(ctx, bought, products, items)
	for i, m := range matches {
		found[i].known, found[i].list = m.product, m.items
	}
	return err
}

// store puts one product into the fridge and adds it to the report.
func (s *Groceries) store(ctx context.Context, g grocery, done *domain.Groceries) error {
	products, err := s.fridge.Products(ctx) // again, because another photo may have shown the same thing
	if err != nil {
		return err
	}
	if at := slices.IndexFunc(products, func(p domain.Product) bool { return p.ID == g.ProductID }); at >= 0 {
		g.known = &products[at]
	} else if at := slices.IndexFunc(products, func(p domain.Product) bool { return p.Barcode != "" && p.Barcode == g.Draft.Barcode }); at >= 0 {
		g.known = &products[at] // the barcode before the name, because Gemini may read another name
	} else if g.known == nil {
		g.known = findSame(products, g.Draft)
	}
	if g.Draft.Image == "" && (g.known == nil || g.known.Image == "") {
		g.Draft.Image = s.picture(ctx, g)
	}
	g.Draft.StockStatus = domain.StockHave
	if g.known != nil && slices.ContainsFunc(done.Products, func(p domain.Product) bool { return p.ID == g.known.ID }) {
		g.Draft.Quantity = new(float64) // two photos of the same package, rather than two packages
	}
	if g.known == nil && g.Draft.Quantity == nil {
		g.Draft.Quantity = g.Draft.Package
	}
	var product domain.Product
	if g.known != nil {
		if product, err = s.fridge.beforePurchase(ctx, g.known.ID); err != nil {
			return err
		}
		if product, err = s.fridge.restock(ctx, product, g.Draft, g.Origin); err == nil {
			err = s.fridge.replacedChecks(ctx, product.ID)
		}
	} else {
		product, err = s.add(ctx, g)
	}
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(done.Products, func(p domain.Product) bool { return p.ID == product.ID }) {
		done.Products = append(done.Products, product)
	}
	names, err := s.fridge.buyAs(ctx, product.ID, g.list...)
	done.Bought = append(done.Bought, names...)
	journal.Write(ctx, journal.Stored, "product", product, "was_known", g.known != nil, "checked_off", strings.Join(names, ", "), "error", err)
	return err
}

func (s *Groceries) add(ctx context.Context, g grocery) (domain.Product, error) {
	draft := g.Draft
	product, err := s.fridge.AddProduct(ctx, draft, g.Origin)
	if errors.Is(err, domain.ErrInvalid) { // impossible values: keep the product, and somebody can enter the nutrition
		draft.Kcal, draft.Protein, draft.Fat, draft.Carbs, draft.Fiber = 0, 0, 0, 0, nil
		draft.DefaultUnit, draft.GramsPerPiece, draft.Quantity, draft.Package = "g", nil, nil, nil
		return s.fridge.AddProduct(ctx, draft, domain.Origin{Source: domain.SourceShopping})
	}
	return product, err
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
