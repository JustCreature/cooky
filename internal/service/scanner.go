package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/foodfacts"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/journal"
	"github.com/JustCreature/cooky/internal/repo"
)

const (
	labelRules = `Read a photo of food packaging, usually the German "Nährwerte" table.
- Give nutrition per 100 g or 100 ml, never per portion. Convert kJ to kcal if kcal is missing.
- "name" is the product name with the brand in brackets, as the packaging says it. Food without packaging has a simple name in %s.
- "barcode" has the digits printed under the barcode, or is empty.
- "found" is false when the photo shows neither a nutrition table nor a food that you recognise.
- Without a readable nutrition table, for example for a lemon or the front of a package, use typical values for this food.
- "basis" is "label" when you read the values from a nutrition table, and "estimate" when they are typical values.
- "default_unit" is "ml" for liquids, "pcs" for food that people count, such as eggs, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".
` + packageRule + confidenceRule

	packageRule = `- "package_quantity" is what one package holds in default_unit, as it is printed on it: 500 for "500 g", 1500 for "1.5 l", 10 for ten eggs.
  It is 0 when the photos do not show it, and for food without a package. Never guess it.
`

	estimateRules = `Give typical nutrition values for a food, per 100 g of the raw edible part.
- Keep "name" as it was given. "barcode" is empty.
- "found" is false when it is not food.
- "default_unit" is "ml" for liquids, "pcs" for food that people count, such as eggs, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".
- "basis" is "estimate", and "package_quantity" is 0.
` + confidenceRule

	confidenceRule = `- "fiber_100g" is the fiber ("Ballaststoffe"), which "carbs_100g" does not include. "fiber_basis" is "label" when the nutrition table shows it. Many tables do
  not: then it is what this food typically has, and "fiber_basis" is "estimate".
- "confidence" is how sure you are of the four nutrition values, from 0 to 100. A sharp, complete table deserves 95 or more; every value
  that is blurred, cut off or converted lowers it. Typical values of plain food such as milk or carrots deserve 75 to 90, values of a
  product whose recipe varies, such as a sauce or a ready meal, 40 to 70, and a guess about something that you hardly recognise less than 40.`

	readable = 1600 // pixels, enough to read small print
)

var barcodePattern = regexp.MustCompile(`^[0-9]{8,14}$`)

// Scanner finds out what a product is from its barcode, a photo or its name.
type Scanner struct {
	products *repo.Products
	facts    *foodfacts.Client
	gemini   *gemini.Client
	uploads  *Uploads
	settings *Settings
	matcher  *Matcher
	fridge   *Fridge
}

// NewScanner returns a Scanner service. Someone is waiting with the product in hand, so g should use fast models.
func NewScanner(products *repo.Products, facts *foodfacts.Client, g *gemini.Client, matcher *Matcher, uploads *Uploads, settings *Settings, fridge *Fridge) *Scanner {
	return &Scanner{products: products, facts: facts, gemini: g, uploads: uploads, settings: settings, matcher: matcher, fridge: fridge}
}

// Barcode looks up a product by the digits of its barcode. Nothing was bought: a product of the fridge is returned as it is.
func (s *Scanner) Barcode(ctx context.Context, barcode string) (domain.ScanResult, error) {
	product, err := s.products.ByBarcode(ctx, barcode)
	if err == nil {
		return domain.ScanResult{ProductID: product.ID, Draft: product.ProductDraft, Origin: product.Origin}, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.ScanResult{}, err
	}
	found, err := s.lookUp(ctx, barcode)
	if errors.Is(err, domain.ErrNotFound) {
		return found, fmt.Errorf("%w: Open Food Facts does not know this barcode, take a photo of the nutrition table", domain.ErrNotFound)
	}
	return found, err
}

// Known returns the product of the fridge that a package belongs to, or nil. Both the id and the barcode can be missing. The barcode
// goes before the id: another barcode is another product, also when somebody thought of the entry of the shopping list.
func (s *Scanner) Known(ctx context.Context, id int64, barcode string) (*domain.Product, error) {
	if barcode != "" {
		if owner, err := found(s.products.ByBarcode(ctx, barcode)); err != nil || owner != nil {
			return owner, err
		}
	}
	if id == 0 {
		return nil, nil
	}
	known, err := s.products.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if barcode != "" && known.Barcode != "" && !known.HasNutrition() { // it would get the values of another product
		return nil, nil
	}
	return &known, nil
}

// Package makes sure that the fridge knows the product that somebody ate from a package. Known is what Known has found. What the
// barcode says goes before what was read from the nutrition table: first our own fridge, then Open Food Facts. The source is
// empty when nobody has read a table. The grams are what was eaten, and check can refuse the product before anything is stored. After an
// error, the picture of seen still belongs to the caller.
func (s *Scanner) Package(ctx context.Context, known *domain.Product, seen domain.ScanResult, grams float64, check func(domain.ProductDraft) error) (domain.Product, error) {
	if known != nil && known.HasNutrition() && (known.Barcode != "" || seen.Draft.Barcode == "") {
		if (seen.Draft.Image == "" || known.Image != "") && (seen.Draft.Pieces == nil || known.Pieces != nil) {
			s.uploads.Remove(ctx, seen.Draft.Image)
			return *known, nil // nothing to learn
		}
		seen.Origin = domain.Origin{Source: domain.SourceShopping} // only the picture and the package
		return s.fridge.Remember(ctx, known, seen, grams, check)
	}
	photo := seen.Draft.Image
	if seen.Draft.Barcode != "" {
		facts, err := s.lookUp(ctx, seen.Draft.Barcode)
		switch {
		case err == nil:
			seen = withFacts(seen, facts)
		case !errors.Is(err, domain.ErrNotFound):
			slog.WarnContext(ctx, "product lookup failed, using the nutrition table", "err", err)
		}
	}
	var product domain.Product
	err := fmt.Errorf("%w: nobody knows the values of this barcode, so per_100g from the nutrition table is needed", domain.ErrInvalid)
	if seen.Source != "" || known != nil && known.HasNutrition() {
		product, err = s.fridge.Remember(ctx, known, seen, grams, check)
	}
	if seen.Draft.Image != photo { // Open Food Facts has a better one
		switch {
		case err == nil:
			s.uploads.Remove(ctx, photo)
		case errors.Is(err, domain.ErrInvalid) || errors.Is(err, domain.ErrConflict): // nothing was stored
			s.uploads.Remove(ctx, seen.Draft.Image)
		}
	}
	return product, err
}

// withFacts prefers Open Food Facts to what was seen on a package, except for its name: that is in the language of the household.
func withFacts(seen, facts domain.ScanResult) domain.ScanResult {
	name, read := seen.Draft.Name, seen.Draft
	seen.Draft, seen.PackageName = facts.Draft, facts.Draft.Name
	if name != "" {
		seen.Draft.Name = name
	}
	if seen.Draft.Package == nil { // then they do not know the unit either
		seen.Draft.DefaultUnit = read.DefaultUnit
	}
	seen.Draft.LearnPackage(read, false)
	seen.Draft.Image = cmp.Or(seen.Draft.Image, read.Image)
	seen.Draft.LearnFiber(read) // volunteers often leave it out
	if facts.Source == domain.SourceFacts && !seen.Draft.Overfull() {
		seen.Origin = facts.Origin
		return seen
	}
	// Volunteers entered only the name, or nonsense.
	seen.Draft.Kcal, seen.Draft.Protein, seen.Draft.Fat, seen.Draft.Carbs = read.Kcal, read.Protein, read.Fat, read.Carbs
	seen.Draft.Fiber, seen.Draft.FiberSource = read.Fiber, read.FiberSource
	return seen
}

// found turns "not found" into nil.
func found(product domain.Product, err error) (*domain.Product, error) {
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	return &product, err
}

// bought turns what was recognised into what the fridge has with it: one package more. It is a suggestion and stores nothing.
func (s *Scanner) bought(ctx context.Context, seen domain.ScanResult) (domain.ScanResult, error) {
	if seen.ProductID == 0 {
		seen.Draft.Quantity = seen.Draft.Package
		return seen, nil
	}
	product, err := s.fridge.beforePurchase(ctx, seen.ProductID)
	if err != nil {
		return seen, err
	}
	pack := seen.Draft
	seen.Draft, seen.Origin = refreshed(product, pack, seen.Origin)
	if pack.Image != seen.Draft.Image { // the product has a picture already
		s.uploads.Remove(ctx, pack.Image)
	}
	if !sameName(pack.Name, seen.Draft.Name) {
		seen.PackageName = pack.Name
	}
	return seen, nil
}

// Photo reads a photo of a barcode or a nutrition table. When the fridge already has the product, also under another name,
// the result is that product with what is newly known about it.
func (s *Scanner) Photo(ctx context.Context, photo []byte) (domain.ScanResult, error) {
	seen, err := s.look(ctx, photo)
	if err != nil {
		return seen, err
	}
	if seen.ProductID != 0 {
		return s.bought(ctx, seen)
	}
	products, err := s.products.List(ctx)
	if err != nil {
		return seen, err
	}
	known := findSame(products, seen.Draft)
	if known == nil {
		quick, cancel := context.WithTimeout(ctx, matchTime)
		defer cancel()
		matches, err := s.matcher.match(quick, []purchase{{seen.Draft.Name, seen.Draft.Barcode}}, products, nil)
		if err != nil {
			slog.WarnContext(ctx, "the scanned product was not compared with the fridge", "err", err)
		}
		known = matches[0].product
	}
	if known != nil {
		seen.ProductID = known.ID
	}
	return s.bought(ctx, seen)
}

// look tries, in this order: our own fridge, Open Food Facts, and Gemini.
func (s *Scanner) look(ctx context.Context, photo []byte) (domain.ScanResult, error) {
	img, err := images.Decode(photo)
	if err != nil {
		return domain.ScanResult{}, err
	}
	var facts domain.ScanResult
	barcode := images.Barcode(img)
	journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, photo), "barcode", barcode)
	if barcode != "" {
		if known, err := s.known(ctx, barcode); err != nil || known != nil {
			return deref(known), err
		}
		facts, err = s.lookUp(ctx, barcode)
		if err == nil && facts.Source == domain.SourceFacts {
			return facts, nil
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			slog.WarnContext(ctx, "product lookup failed, asking Gemini", "err", err)
		}
	}
	photo, err = images.JPEG(img, readable)
	if err != nil {
		return domain.ScanResult{}, err
	}
	language, err := s.settings.language(ctx)
	if err != nil {
		return domain.ScanResult{}, err
	}
	seen, err := s.ask(ctx, fmt.Sprintf(labelRules, language), "What is this product?", gemini.Attachment{MIME: "image/jpeg", Data: photo})
	if err != nil {
		if facts.Draft.Name != "" { // the name alone is still useful
			return facts, nil
		}
		return domain.ScanResult{}, err
	}
	if facts.Draft.Name != "" {
		seen.Draft.Name, seen.Draft.Category, seen.Draft.Image = facts.Draft.Name, facts.Draft.Category, facts.Draft.Image
	}
	if barcode != "" {
		seen.Draft.Barcode = barcode
		return seen, nil
	}
	if seen.Draft.Barcode != "" { // too blurry for the decoder, but Gemini could read the digits
		known, err := s.known(ctx, seen.Draft.Barcode)
		if err != nil {
			return domain.ScanResult{}, err
		}
		if known != nil {
			return withAmounts(*known, seen), nil
		}
	}
	return seen, nil
}

// withAmounts adds how much a photo shows to what the barcode on it says.
func withAmounts(known, seen domain.ScanResult) domain.ScanResult {
	known.Draft.Quantity = inUnitOf(known.Draft, seen.Draft, seen.Draft.Quantity)
	if known.Draft.Package == nil {
		known.Draft.Package = inUnitOf(known.Draft, seen.Draft, seen.Draft.Package)
	}
	return known
}

// Estimate suggests nutrition values for food without a label, such as vegetables.
func (s *Scanner) Estimate(ctx context.Context, name string) (domain.ScanResult, error) {
	return s.ask(ctx, estimateRules, name)
}

func (s *Scanner) known(ctx context.Context, barcode string) (*domain.ScanResult, error) {
	product, err := s.products.ByBarcode(ctx, barcode)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	product.StockStatus, product.Quantity = domain.StockHave, nil // scanned because it was bought again: one package
	return &domain.ScanResult{ProductID: product.ID, Draft: product.ProductDraft, Origin: product.Origin}, nil
}

func (s *Scanner) lookUp(ctx context.Context, barcode string) (domain.ScanResult, error) {
	found, err := s.facts.Find(ctx, barcode)
	if err != nil {
		return domain.ScanResult{}, err
	}
	draft := plausible(found.Draft)
	if found.Picture != "" {
		data, err := s.facts.Picture(ctx, found.Picture)
		if err == nil {
			draft.Image, err = s.uploads.Save(data)
		}
		if err != nil {
			slog.WarnContext(ctx, "product picture failed", "err", err)
		}
	}
	if !found.Nutrition {
		return domain.ScanResult{Draft: draft, Origin: domain.Origin{Source: domain.SourceShopping}}, nil
	}
	return domain.ScanResult{Draft: draft, Origin: domain.FactsOrigin(draft)}, nil
}

// byBarcode returns what the fridge or Open Food Facts knows. The source is "shopping" when that is only a name.
func (s *Scanner) byBarcode(ctx context.Context, barcode string) (domain.ScanResult, error) {
	if known, err := s.known(ctx, barcode); err != nil || known != nil {
		return deref(known), err
	}
	return s.lookUp(ctx, barcode)
}

// seenProduct is how Gemini describes a product.
type seenProduct struct {
	domain.ProductDraft
	Basis      string  `json:"basis"`
	FiberBasis string  `json:"fiber_basis"`
	Confidence float64 `json:"confidence"`
}

func (p seenProduct) result() domain.ScanResult {
	p.StockStatus, p.FiberSource = domain.StockHave, seenBy(p.FiberBasis, 0).Source
	return domain.ScanResult{Draft: plausible(p.ProductDraft), Origin: seenBy(p.Basis, p.Confidence)}
}

func productSchema() (properties map[string]any, required []string) {
	number := map[string]any{"type": "number"}
	properties = map[string]any{
		"name": text(), "barcode": text(), "category": choice(categories...), "default_unit": choice("g", "ml", "pcs"),
		"kcal_100g": number, "protein_100g": number, "fat_100g": number, "carbs_100g": number, "fiber_100g": number, "grams_per_piece": number, "package_quantity": number,
		"basis": choice(domain.SourceLabel, domain.SourceEstimate), "fiber_basis": choice(domain.SourceLabel, domain.SourceEstimate), "confidence": number,
	}
	return properties, []string{
		"name", "barcode", "category", "default_unit",
		"kcal_100g", "protein_100g", "fat_100g", "carbs_100g", "fiber_100g", "grams_per_piece", "package_quantity", "basis", "fiber_basis", "confidence",
	}
}

func (s *Scanner) ask(ctx context.Context, rules, question string, photo ...gemini.Attachment) (domain.ScanResult, error) {
	var answer struct {
		seenProduct
		Found bool `json:"found"`
	}
	properties, required := productSchema()
	properties["found"] = map[string]any{"type": "boolean"}
	if err := s.gemini.JSON(ctx, rules, question, object(properties, append(required, "found")...), &answer, photo...); err != nil {
		return domain.ScanResult{}, err
	}
	if !answer.Found {
		return domain.ScanResult{}, fmt.Errorf("%w: no product recognised", domain.ErrInvalid)
	}
	return answer.result(), nil
}

// seenBy is the origin of values from Gemini.
func seenBy(basis string, confidence float64) domain.Origin {
	if basis != domain.SourceLabel { // also when it says something else: a guess is the careful answer
		basis = domain.SourceEstimate
	}
	return domain.From(basis, int(math.Round(confidence)))
}

// plausible makes a draft from the outside world fit our own rules. People check it before it is saved.
func plausible(d domain.ProductDraft) domain.ProductDraft {
	if name := []rune(strings.TrimSpace(d.Name)); len(name) > 120 {
		d.Name = string(name[:120])
	}
	if !barcodePattern.MatchString(d.Barcode) {
		d.Barcode = ""
	}
	if !slices.Contains(categories, d.Category) {
		d.Category = "other"
	}
	if !slices.Contains([]string{"g", "ml", "pcs"}, d.DefaultUnit) {
		d.DefaultUnit = "g"
	}
	d.Kcal, d.Protein, d.Fat, d.Carbs = within(d.Kcal, 950), within(d.Protein, 100), within(d.Fat, 100), within(d.Carbs, 100)
	if d.Fiber != nil {
		fiber := within(*d.Fiber, 100)
		if d.Fiber = &fiber; d.Overfull() {
			d.Fiber = nil // nobody knows it
		}
	}
	d.SettleFiber()
	if d.GramsPerPiece != nil && (*d.GramsPerPiece < 0.1 || *d.GramsPerPiece > 10000) {
		d.GramsPerPiece = nil
	}
	for _, amount := range []**float64{&d.Quantity, &d.Package, &d.Pieces} { // 0 means that nobody has seen it
		if *amount != nil && (**amount <= 0 || **amount > domain.MaxAmount) {
			*amount = nil
		}
	}
	d.SettlePackage(nil)
	return d
}

// within rounds to one decimal, like a label.
func within(value, limit float64) float64 { return math.Round(min(max(value, 0), limit)*10) / 10 }

func deref(r *domain.ScanResult) domain.ScanResult {
	if r == nil {
		return domain.ScanResult{}
	}
	return *r
}
