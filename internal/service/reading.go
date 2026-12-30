package service

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

// Photos in the chat, a scan in the app and food that somebody ate end here: the model only says what it sees, and decided puts that together with
// what the barcode says.
const (
	unitRules = `- "default_unit" is "ml" for liquids, "pcs" for food that people eat by the piece, such as eggs, buns, patties, wraps, dumplings and bars, but never for milk, sauces or
  cheese, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".
`

	confidenceRule = `- "fiber_100g" is the fiber ("Ballaststoffe"), which "carbs_100g" does not include. "fiber_basis" is "label" when the nutrition table shows it. Many tables do
  not: then it is what this food typically has, and "fiber_basis" is "estimate".
- "confidence" is how sure you are of the four nutrition values, from 0 to 100. A sharp, complete table deserves 95 or more; every value
  that is blurred, cut off or converted lowers it. Typical values of plain food such as milk or carrots deserve 75 to 90, values of a
  product whose recipe varies, such as a sauce or a ready meal, 40 to 70, and a guess about something that you hardly recognise less than 40.`

	// productRules needs the language of the kitchen.
	productRules = `- "name" is the product name with the brand in brackets, as the packaging says it. Food without a package has a simple name in %s.
- "barcode" has the digits printed under the barcode. It is empty when you cannot read all of them.
- "basis" is "label" when you copy the values from a nutrition table (German "Nährwerte"), and "estimate" when there is no readable one and they are typical values for this food.
- Give nutrition per 100 g or 100 ml, never per portion. Convert kJ to kcal if kcal is missing.
- "size" is what the package says about how much it holds, with pieces as pcs: "400 g", "8 x 40 g", "1 l" or "4 pcs, 400 g". It is empty when no photo shows it. Never guess it.
` + unitRules + confidenceRule

	labelRules = `Read a photo of a product, usually of its nutrition table.
- "found" is false when the photo shows neither a nutrition table nor a food that you recognise.
` + productRules

	estimateRules = `Give typical nutrition values for a food, per 100 g of the raw edible part.
- Keep "name" as it was given. "barcode" and "size" are empty, and "basis" is "estimate".
- "found" is false when it is not food.
` + unitRules + confidenceRule
)

// seenProduct is how Gemini describes a product.
type seenProduct struct {
	domain.ProductDraft
	Size       string  `json:"size"` // as it is printed on the package
	Basis      string  `json:"basis"`
	FiberBasis string  `json:"fiber_basis"`
	Confidence float64 `json:"confidence"`
}

func (p seenProduct) result() domain.ScanResult {
	d := p.ProductDraft
	d.StockStatus, d.FiberSource, d.Quantity = domain.StockHave, seenBy(p.FiberBasis, 0).Source, nil
	d = plausible(d)
	counted := d.DefaultUnit == "pcs"
	d.ReadPackage(p.Size)
	return domain.ScanResult{Draft: d, Origin: seenBy(p.Basis, p.Confidence), Counted: counted}
}

func productSchema() (properties map[string]any, required []string) {
	number := map[string]any{"type": "number"}
	properties = map[string]any{
		"name": text(), "barcode": text(), "category": choice(categories...), "default_unit": choice("g", "ml", "pcs"), "size": text(),
		"kcal_100g": number, "protein_100g": number, "fat_100g": number, "carbs_100g": number, "fiber_100g": number, "grams_per_piece": number,
		"basis": choice(domain.SourceLabel, domain.SourceEstimate), "fiber_basis": choice(domain.SourceLabel, domain.SourceEstimate), "confidence": number,
	}
	return properties, []string{
		"name", "barcode", "category", "default_unit", "size",
		"kcal_100g", "protein_100g", "fat_100g", "carbs_100g", "fiber_100g", "grams_per_piece", "basis", "fiber_basis", "confidence",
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

// decided puts together what the barcode of a package says and what was read from it. Both can be missing, and what nobody knows has the source
// "shopping". A nutrition table that was read well goes before the database, and what a person has typed before both.
func decided(facts, seen domain.ScanResult) domain.ScanResult {
	usable := facts.Source == domain.SourceFacts && !facts.Draft.Overfull()
	if seen.Source == domain.SourceLabel {
		var database *domain.ProductDraft
		if usable {
			database = &facts.Draft
		}
		read := 0
		if seen.Confidence != nil {
			read = *seen.Confidence
		}
		seen.Origin = domain.LabelOrigin(seen.Draft, read, database)
	}
	values, other := facts, domain.ProductDraft{}
	switch {
	case seen.Source != "" && (!usable || seen.Rank() > facts.Rank()):
		if values = seen; usable {
			other = facts.Draft
		}
	case usable:
		other = seen.Draft
	default:
		values = domain.ScanResult{Origin: domain.Origin{Source: domain.SourceShopping}}
	}

	d := facts.Draft
	if d.Name == "" { // nobody knows this barcode, or there is none
		d.Name, d.Category = seen.Draft.Name, seen.Draft.Category
	}
	d.StockStatus = domain.StockHave
	d.Barcode, d.Image = cmp.Or(d.Barcode, seen.Draft.Barcode), cmp.Or(d.Image, seen.Draft.Image)
	d.Kcal, d.Protein, d.Fat, d.Carbs = values.Draft.Kcal, values.Draft.Protein, values.Draft.Fat, values.Draft.Carbs
	d.Fiber, d.FiberSource = values.Draft.Fiber, values.Draft.FiberSource
	if d.LearnFiber(other); d.Overfull() { // it does not belong to these values
		d.Fiber, d.FiberSource = values.Draft.Fiber, values.Draft.FiberSource
	}
	if d.Package == nil && d.Pieces == nil {
		d.DefaultUnit, d.Package, d.Pieces = cmp.Or(seen.Draft.DefaultUnit, d.DefaultUnit, "g"), seen.Draft.Package, seen.Draft.Pieces
		d.GramsPerPiece = cmp.Or(seen.Draft.GramsPerPiece, d.GramsPerPiece)
	} else if d.LearnPackage(seen.Draft, false); seen.Draft.DefaultUnit == "pcs" || seen.Draft.Package != nil {
		d.ChangeUnit(seen.Draft.DefaultUnit)
	}
	return domain.ScanResult{Draft: d, Origin: values.Origin, Counted: seen.Counted}
}

// combined is what is known about a package, for the product that it is in the fridge, or nil. What that got from the database earlier is compared with
// the label, too.
func combined(known *domain.Product, facts, seen domain.ScanResult) domain.ScanResult {
	if known != nil && facts.Source == "" && known.Source == domain.SourceFacts {
		facts = domain.ScanResult{Origin: known.Origin, Draft: domain.ProductDraft{
			Kcal: known.Kcal, Protein: known.Protein, Fat: known.Fat, Carbs: known.Carbs, Fiber: known.Fiber, FiberSource: known.FiberSource,
		}}
	}
	result := decided(facts, seen)
	if known != nil {
		result.ProductID, result.Draft.Barcode = known.ID, cmp.Or(known.Barcode, result.Draft.Barcode)
	}
	return result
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
	if d.TinyPackage() {
		d.Package = nil
	}
	d.SettlePackage(nil)
	return d
}

// within rounds to one decimal, like a label.
func within(value, limit float64) float64 { return math.Round(min(max(value, 0), limit)*10) / 10 }
