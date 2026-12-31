package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/journal"
)

const (
	photosAtOnce = 10 // in one question to Gemini, so that it sees the front and the back of a package together
	fewPhotos    = 4  // people take that many of one package

	groceryRules = `These photos show what a household has just bought, and "text" is what they wrote with them. List every food or household product on the photos.
- Photos that arrive together usually show one product from several sides, such as its front and its nutrition table: list it once. Another product is
  only there when a photo clearly shows it. A picture or a recipe on a package is no product.
- "number" is the one of "recognised" when it is that product, also when its name is a little different there. Otherwise it is -1.
- "photos" are all photos that show it, the front of its package first. "alone" is true when that one shows no other product.
- "packages" is how many of it they have bought, as the text says ("add 3", "2 packs of this milk") or as one photo shows. Otherwise it is 1.
- "loose" is how much there is of a food without a package, such as "6 pcs" or "500 g". Otherwise it is empty.
` + productRules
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

// grocery is a product that was recognised on photos.
type grocery struct {
	domain.ScanResult
	packed   packed
	photos   []*groceryPhoto // that show it
	front    *groceryPhoto   // the one of them to show in the fridge, or nil
	packages float64         // that were bought
	loose    string          // how much of it there is without a package
	known    *domain.Product // what it is in the fridge
	list     []int64         // items of the shopping list that it covers
}

// PutAway recognises the products on photos and puts them into the fridge. The barcodes are looked up in the fridge and in Open Food Facts, and Gemini
// reads the packages. The text says what people have written about the photos, for example how many packages it were, and counted is what this text has
// already put into the fridge, or nil: the photos show the same purchase.
func (s *Groceries) PutAway(ctx context.Context, text string, photos []domain.ChatFile, counted map[int64]float64) (domain.Groceries, error) {
	var done domain.Groceries
	var found []grocery
	var err error
	for chunk := range slices.Chunk(photos, photosAtOnce) {
		if found, err = s.recognise(ctx, text, chunk, found, &done); err != nil { // nothing is stored yet, so sending the photos again does not count them twice
			return domain.Groceries{}, err
		}
	}
	found = slices.DeleteFunc(found, func(g grocery) bool { return g.Draft.Name == "" }) // a barcode that nobody knows, on a photo that shows nothing else
	if err := s.match(ctx, found); err != nil {
		slog.WarnContext(ctx, "groceries were not compared with the fridge", "err", err) // names that are equal still match
	}
	for _, g := range found {
		if err := s.store(ctx, g, counted, &done); err != nil {
			return done, err
		}
	}
	return done, nil
}

// groceryPhoto is a photo with the number of the product whose barcode it shows, or -1.
type groceryPhoto struct {
	image.Image
	text   string
	number int
	shared bool   // it shows several products
	name   string // once it is stored
}

// recognise adds the products on some photos to the ones that others have shown.
func (s *Groceries) recognise(ctx context.Context, text string, files []domain.ChatFile, found []grocery, done *domain.Groceries) ([]grocery, error) {
	photos := make([]*groceryPhoto, 0, len(files))
	enough, sure := text == "", text == "" // without a question to Gemini, and when Gemini does not answer
	for _, f := range files {
		img, err := images.DecodePhoto(f.Data)
		if err != nil {
			return nil, err
		}
		photo := &groceryPhoto{Image: img, text: f.Text, number: -1}
		code := images.Barcode(img)
		journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, f.Data), "barcode", code)
		if code != "" {
			photo.number = slices.IndexFunc(found, func(g grocery) bool { return g.packed.barcode == code })
			if photo.number < 0 {
				p := s.scanner.identify(ctx, code)
				photo.number = len(found)
				found = append(found, grocery{ScanResult: p.result(), packed: p, packages: 1})
			}
			found[photo.number].photos = append(found[photo.number].photos, photo)
		}
		silent := photo.number >= 0 && f.Text == ""
		sure = sure && silent && found[photo.number].packed.sure()
		enough = enough && sure && found[photo.number].packed.known != nil && found[photo.number].packed.known.Complete()
		photos = append(photos, photo)
	}
	if enough {
		return found, nil
	}
	seen, err := s.look(ctx, text, photos, found)
	if err != nil && sure {
		slog.WarnContext(ctx, "nobody has read the labels, using the barcodes", "err", err)
		return found, nil
	}
	if err != nil {
		return nil, err
	}
	seen = withoutInvented(ctx, seen, photos, found, done)
	for i, p := range seen {
		others := slices.Delete(slices.Clone(seen), i, i+1)
		number := p.which(others, photos, found)
		if number < 0 {
			number = len(found)
			found = append(found, grocery{packages: 1})
			if validBarcode(p.Draft.Barcode) { // too blurry for the decoder, but Gemini could read the digits
				found[number].packed = s.scanner.identify(ctx, p.Draft.Barcode)
			} else {
				p.Draft.Barcode = ""
			}
		}
		found[number].learn(p, number, others, photos)
	}
	return found, nil
}

// withoutInvented leaves out what is probably no product of its own, and reports it. Without that, the others are alone on their photos.
func withoutInvented(ctx context.Context, seen []seenGrocery, photos []*groceryPhoto, found []grocery, done *domain.Groceries) []seenGrocery {
	seen = slices.DeleteFunc(seen, func(p seenGrocery) bool { return p.Draft.Name == "" })
	bought := make([]seenGrocery, 0, len(seen))
	for i, p := range seen {
		others := slices.Delete(slices.Clone(seen), i, i+1)
		if p.which(others, photos, found) < 0 && p.doubtful(others, photos) {
			slog.InfoContext(ctx, "a product that is probably only on the package of another one", "name", p.Draft.Name)
			done.Doubtful = append(done.Doubtful, p.Draft.Name)
			continue
		}
		bought = append(bought, p)
	}
	for i := range bought {
		bought[i].alone = bought[i].alone || len(bought) < len(seen)
	}
	return bought
}

// seenGrocery is what Gemini says about a product on some photos.
type seenGrocery struct {
	domain.ScanResult
	number   int // of the products that are recognised already, or -1
	photos   []int
	alone    bool // on the first of these photos
	packages float64
	loose    string
}

// which returns the number of the product that this is, when it is recognised already, or -1. A barcode says more than the opinion of a model.
func (p seenGrocery) which(others []seenGrocery, photos []*groceryPhoto, found []grocery) int {
	if p.Draft.Barcode != "" {
		if at := slices.IndexFunc(found, func(g grocery) bool { return g.packed.barcode == p.Draft.Barcode }); at >= 0 {
			return at
		}
	}
	shown := slices.ContainsFunc(p.photos, func(photo int) bool { return photos[photo].number == p.number })
	if p.number >= 0 && p.number < len(found) && (shown || !validBarcode(p.Draft.Barcode) || found[p.number].packed.barcode == "") { // another barcode is another product
		return p.number
	}
	for i, photo := range p.photos {
		if number := photos[photo].number; number >= 0 && (i == 0 && p.alone || !onPhoto(others, photo)) { // nobody else can have that barcode
			return number
		}
	}
	return -1
}

// doubtful reports whether something new is probably no product of its own: a few photos have only one barcode, and none of them shows only this. A box of
// mozzarella sticks came with an invented chocolate cake. When there are many things, somebody has photographed the whole purchase.
func (p seenGrocery) doubtful(others []seenGrocery, photos []*groceryPhoto) bool {
	var codes []int
	for _, photo := range photos {
		if photo.number >= 0 && !slices.Contains(codes, photo.number) {
			codes = append(codes, photo.number)
		}
	}
	own := slices.ContainsFunc(p.photos, func(photo int) bool { return photos[photo].number < 0 && !onPhoto(others, photo) })
	return len(photos) <= fewPhotos && len(codes) == 1 && len(others) > 0 && len(others) < fewPhotos && !own
}

func onPhoto(products []seenGrocery, photo int) bool {
	return slices.ContainsFunc(products, func(p seenGrocery) bool { return slices.Contains(p.photos, photo) })
}

// learn adds what somebody has seen on photos. The number is the one of this product, and the others are on the same photos.
func (g *grocery) learn(p seenGrocery, number int, others []seenGrocery, photos []*groceryPhoto) {
	seen := p.ScanResult
	if before := g.packed.seen; before.Draft.Name != "" { // Gemini has listed it twice, or on the photos before. A table says more than the front
		if seen.Source != domain.SourceLabel && before.Source == domain.SourceLabel {
			before, seen = seen, before
		}
		seen.Draft.LearnPackage(before.Draft, false)
	}
	g.packed.seen = seen
	g.ScanResult = g.packed.result()
	g.packages = max(g.packages, p.packages)
	g.loose = p.loose
	for i, at := range p.photos {
		photo := photos[at]
		if !slices.Contains(g.photos, photo) {
			g.photos = append(g.photos, photo)
		}
		// Not only the model has to say so: the mandarins once had the picture of the carrots next to them.
		photo.shared = photo.shared || i == 0 && !p.alone || onPhoto(others, at) || photo.number >= 0 && photo.number != number
		if i == 0 && g.front == nil && !photo.shared && photo.number < 0 { // the side with the barcode is hardly ever the front
			g.front = photo
		}
	}
}

// look asks Gemini about photos.
func (s *Groceries) look(ctx context.Context, text string, photos []*groceryPhoto, found []grocery) ([]seenGrocery, error) {
	type note struct {
		Photo  int    `json:"photo"`
		Text   string `json:"text,omitempty"`
		Number *int   `json:"shows_barcode_of,omitempty"`
	}
	type product struct {
		Number  int    `json:"number"`
		Barcode string `json:"barcode,omitempty"`
		Name    string `json:"name,omitempty"`
	}
	question := struct {
		Text       string    `json:"text"`
		Photos     []note    `json:"photos"`
		Recognised []product `json:"recognised"`
	}{Text: text, Photos: []note{}, Recognised: []product{}}
	attachments := make([]gemini.Attachment, 0, len(photos))
	for i, photo := range photos {
		small, err := images.JPEG(photo.Image, readable)
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, gemini.Attachment{MIME: "image/jpeg", Data: small})
		n := note{Photo: i, Text: photo.text}
		if photo.number >= 0 {
			n.Number = &photo.number
		}
		question.Photos = append(question.Photos, n)
	}
	for i, g := range found {
		question.Recognised = append(question.Recognised, product{i, g.packed.barcode, g.Draft.Name})
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Products []struct {
			seenProduct
			Number   *int    `json:"number"`
			Photos   []int   `json:"photos"`
			Alone    bool    `json:"alone"`
			Packages float64 `json:"packages"`
			Loose    string  `json:"loose"`
		} `json:"products"`
	}
	properties, required := productSchema()
	integer := map[string]any{"type": "integer"}
	properties["number"], properties["photos"], properties["alone"] = integer, list(integer), map[string]any{"type": "boolean"}
	properties["packages"], properties["loose"] = integer, map[string]any{"type": "string"}
	required = append(required, "number", "photos", "alone", "packages", "loose")
	language, err := s.scanner.settings.language(ctx)
	if err != nil {
		return nil, err
	}
	schema := object(map[string]any{"products": list(object(properties, required...))}, "products")
	if err := s.gemini.JSON(ctx, fmt.Sprintf(groceryRules, language), string(raw), schema, &answer, attachments...); err != nil {
		return nil, err
	}
	seen := make([]seenGrocery, 0, len(answer.Products))
	for _, p := range answer.Products {
		one := seenGrocery{ScanResult: p.result(), number: -1, alone: p.Alone, packages: 1, loose: p.Loose}
		if p.Number != nil {
			one.number = *p.Number
		}
		if p.Packages > 1 && p.Packages <= mostPackages {
			one.packages = p.Packages
		}
		one.photos = slices.DeleteFunc(p.Photos, func(photo int) bool { return photo < 0 || photo >= len(photos) })
		seen = append(seen, one)
	}
	return seen, nil
}

// mostPackages of one product that somebody buys at once. More is a number that belongs to something else, such as a price.
const mostPackages = 50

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
		bought[i] = purchase{g.Draft.Name, g.Draft.Barcode, g.ProductID != 0}
	}
	matches, err := s.matcher.match(ctx, bought, products, items)
	for i, m := range matches {
		found[i].known, found[i].list = m.product, m.items
	}
	return err
}

// store puts one product into the fridge and adds it to the report.
func (s *Groceries) store(ctx context.Context, g grocery, counted map[int64]float64, done *domain.Groceries) error {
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
	g.Draft.StockStatus = domain.StockHave
	if g.loose != "" {
		if amount, unit, ok := domain.ParseAmount(g.loose); ok && amount > 0 {
			if converted, ok := g.Draft.InUnit(amount, cmp.Or(unit, g.Draft.DefaultUnit)); ok && converted <= domain.MaxAmount {
				g.Draft.Quantity = &converted
			}
		}
	}
	if g.known != nil && slices.ContainsFunc(done.Products, func(p domain.Product) bool { return p.ID == g.known.ID }) {
		g.Draft.Quantity = new(float64) // two photos of the same package, rather than two packages
	}
	var product domain.Product
	if g.known != nil {
		if product, err = s.fridge.beforePurchase(ctx, g.known.ID); err != nil {
			return err
		}
		if amount := counted[product.ID]; amount > 0 {
			if g.Draft.Quantity == nil && g.Draft.Package == nil && product.Package == nil {
				g.Draft.Quantity = new(float64) // the photo does not know better
			} else {
				product.Forget(amount)
			}
			delete(counted, product.ID)
		}
		if product, err = s.fridge.restock(ctx, product, g.Draft, g.Origin, g.packages); err == nil {
			err = s.fridge.replacedChecks(ctx, product.ID)
		}
	} else {
		if g.Draft.Quantity == nil && g.Draft.Package != nil {
			g.Draft.Quantity = new(*g.Draft.Package * g.packages)
		}
		product, err = s.add(ctx, g)
	}
	if name := g.packed.seen.Draft.Name; err == nil && g.packed.barcode != "" && !sameName(name, product.Name) { // next time, there may be only the front
		if err = s.fridge.products.LearnName(ctx, product.ID, name); err == nil {
			s.fridge.completeDishes(ctx, product.ID, true)
		}
	}
	if err != nil {
		return err
	}
	s.keepPhotos(ctx, product.ID, g)
	if !slices.ContainsFunc(done.Products, func(p domain.Product) bool { return p.ID == product.ID }) {
		done.Products = append(done.Products, product)
		if g.packages > 1 && g.loose == "" && product.Quantity == nil {
			done.Unsized = append(done.Unsized, domain.Packages{Name: product.Name, Count: g.packages})
		}
		if g.Counted && g.loose == "" && product.Pieces == nil {
			done.Uncounted = append(done.Uncounted, product.Name)
		}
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
		draft.DefaultUnit, draft.GramsPerPiece, draft.Quantity, draft.Package, draft.Pieces = "g", nil, nil, nil, nil
		return s.fridge.AddProduct(ctx, draft, domain.Origin{Source: domain.SourceShopping})
	}
	return product, err
}

// keepPhotos stores all photos that show a product, each only once, also when it shows several of them.
func (s *Groceries) keepPhotos(ctx context.Context, id int64, g grocery) {
	for _, photo := range g.photos {
		if photo.name == "" {
			var err error
			if photo.name, err = s.scanner.uploads.savePhoto(photo.Image); err != nil {
				slog.WarnContext(ctx, "saving a photo of a product failed", "product", id, "err", err)
				continue
			}
		}
		fit := domain.PhotoOfSide
		switch {
		case photo.shared:
			fit = domain.PhotoOfMore
		case photo == g.front:
			fit = domain.PhotoOfFront
		}
		s.fridge.keepPhotos(ctx, id, fit, photo.name)
	}
	s.fridge.hub.Publish(TopicFridge)
}
