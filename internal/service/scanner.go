package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/foodfacts"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/journal"
	"github.com/JustCreature/cooky/internal/repo"
)

const (
	readable  = 1600             // pixels, enough to read small print
	labelTime = 10 * time.Second // how long somebody with the product in their hand waits for the label, when the barcode is known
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

// Package makes sure that the fridge knows the product that somebody ate from a package. Known is what Known has found, and seen what the assistant
// has read from the package or was told. The source of seen is empty when nobody knows any values. The grams are what was eaten, and check can refuse the
// product before anything is stored. After an error, the picture of seen still belongs to the caller.
func (s *Scanner) Package(ctx context.Context, known *domain.Product, seen domain.ScanResult, grams float64, check func(domain.ProductDraft) error) (domain.Product, error) {
	rated := known != nil && known.HasNutrition()
	if rated && !teaches(seen, *known) {
		s.uploads.Remove(ctx, seen.Draft.Image)
		return *known, nil
	}
	name, photo := seen.Draft.Name, seen.Draft.Image
	var facts domain.ScanResult
	if seen.Draft.Barcode != "" && (!rated || known.Barcode == "") {
		var err error
		if facts, err = s.lookUp(ctx, seen.Draft.Barcode); err != nil && !errors.Is(err, domain.ErrNotFound) {
			slog.WarnContext(ctx, "product lookup failed, using the nutrition table", "err", err)
		}
	}
	seen = combined(known, facts, seen)
	if name != "" { // it is in the language of the household
		seen.Draft.Name, seen.PackageName = name, facts.Draft.Name
	}
	var product domain.Product
	err := fmt.Errorf("%w: nobody knows the values of this barcode, so per_100g from the nutrition table is needed", domain.ErrInvalid)
	if seen.Source != domain.SourceShopping || rated {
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

// teaches reports whether a package says something new about a product of the fridge.
func teaches(seen domain.ScanResult, known domain.Product) bool {
	d := seen.Draft
	return seen.Source == domain.SourceLabel || d.Image != "" && known.Image == "" || d.Barcode != "" && known.Barcode == "" ||
		d.Package != nil && known.Package == nil || d.Pieces != nil && known.Pieces == nil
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
		seen.Draft.Quantity, seen.AskPieces = seen.Draft.Package, seen.Counted && seen.Draft.Pieces == nil
		return seen, nil
	}
	product, err := s.fridge.beforePurchase(ctx, seen.ProductID)
	if err != nil {
		return seen, err
	}
	pack := seen.Draft
	seen.Draft, seen.Origin = refreshed(product, pack, seen.Origin, 1)
	seen.AskPieces = seen.Counted && seen.Draft.Pieces == nil
	if pack.Image != seen.Draft.Image { // the product has a picture already
		s.uploads.Remove(ctx, pack.Image)
	}
	if pack.Name != "" && !sameName(pack.Name, seen.Draft.Name) {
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
		matches, err := s.matcher.match(quick, []purchase{{name: seen.Draft.Name, barcode: seen.Draft.Barcode}}, products, nil)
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

// look finds out what is on a photo. The barcode and the label are asked about at the same time, because somebody is waiting.
func (s *Scanner) look(ctx context.Context, photo []byte) (domain.ScanResult, error) {
	img, err := images.Decode(photo)
	if err != nil {
		return domain.ScanResult{}, err
	}
	barcode := images.Barcode(img)
	journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, photo), "barcode", barcode)
	if photo, err = images.JPEG(img, readable); err != nil {
		return domain.ScanResult{}, err
	}
	language, err := s.settings.language(ctx)
	if err != nil {
		return domain.ScanResult{}, err
	}
	pack := packed{barcode: barcode}
	if barcode != "" {
		if pack.known, err = found(s.products.ByBarcode(ctx, barcode)); err != nil {
			return domain.ScanResult{}, err
		}
		if pack.known != nil && pack.known.Complete() {
			return pack.result(), nil
		}
	}
	reading, cancel := context.WithCancel(ctx)
	defer cancel()
	type read struct {
		domain.ScanResult
		err error
	}
	label := make(chan read, 1)
	go func() {
		seen, err := s.ask(reading, fmt.Sprintf(labelRules, language), "What is this product?", gemini.Attachment{MIME: "image/jpeg", Data: photo})
		label <- read{seen, err}
	}()
	if barcode != "" && pack.known == nil {
		pack = s.identify(ctx, barcode)
	}
	if pack.sure() { // the label is only a bonus then
		defer time.AfterFunc(labelTime, cancel).Stop()
	}
	seen := <-label
	switch {
	case seen.err == nil:
		pack.seen = seen.ScanResult
	case pack.known != nil || pack.facts.Draft.Name != "": // the name alone is still useful
		slog.WarnContext(ctx, "nobody has read the label", "err", seen.err)
	default:
		return domain.ScanResult{}, seen.err
	}
	if code := seen.Draft.Barcode; barcode == "" && validBarcode(code) { // too blurry for the decoder, but Gemini could read the digits
		pack = s.identify(ctx, code)
		pack.seen = seen.ScanResult
	}
	return pack.result(), nil
}

// packed is what is known about a package: the product of the fridge with its barcode, what Open Food Facts says about that, and what was read from it.
type packed struct {
	barcode string // on a photo
	known   *domain.Product
	facts   domain.ScanResult
	seen    domain.ScanResult
}

// identify looks a barcode up in the fridge, and then in Open Food Facts.
func (s *Scanner) identify(ctx context.Context, barcode string) packed {
	p := packed{barcode: barcode}
	var err error
	if p.known, err = found(s.products.ByBarcode(ctx, barcode)); err == nil && p.known == nil {
		if p.facts, err = s.lookUp(ctx, barcode); errors.Is(err, domain.ErrNotFound) {
			err = nil
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "product lookup failed", "err", err)
	}
	return p
}

// sure reports whether the barcode alone says enough.
func (p packed) sure() bool { return p.known != nil || p.facts.Source == domain.SourceFacts }

func (p packed) result() domain.ScanResult {
	if p.known != nil && p.seen.Draft.Name == "" { // nobody has looked at the package
		draft := p.known.ProductDraft
		draft.StockStatus, draft.Quantity = domain.StockHave, nil // it was bought again: one package
		return domain.ScanResult{ProductID: p.known.ID, Draft: draft, Origin: p.known.Origin}
	}
	result := combined(p.known, p.facts, p.seen)
	result.Draft.Barcode = cmp.Or(p.barcode, result.Draft.Barcode) // also when neither Open Food Facts nor Gemini knows it
	return result
}

// Estimate suggests nutrition values for food without a label, such as vegetables.
func (s *Scanner) Estimate(ctx context.Context, name string) (domain.ScanResult, error) {
	return s.ask(ctx, estimateRules, name)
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

// validBarcode checks the last digit of an EAN or UPC barcode, which is a checksum. A digit that was read wrongly would lead to another product.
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
