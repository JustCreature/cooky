package service

import (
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
	"github.com/JustCreature/cooky/internal/repo"
)

const (
	labelRules = `Read a photo of food packaging, usually the German "Nährwerte" table.
- Give nutrition per 100 g or 100 ml, never per portion. Convert kJ to kcal if kcal is missing.
- "name" is the product name with the brand in brackets, in the language of the packaging.
- "barcode" has the digits printed under the barcode, or is empty.
- "found" is false when the photo shows neither a nutrition table nor a food that you recognise.
- For loose food without a label, such as a lemon, use typical values.
- "default_unit" is "ml" for liquids, "pcs" for food that people count, such as eggs, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".`

	estimateRules = `Give typical nutrition values for a food, per 100 g of the raw edible part.
- Keep "name" as it was given. "barcode" is empty.
- "found" is false when it is not food.
- "default_unit" is "ml" for liquids, "pcs" for food that people count, such as eggs, and "g" otherwise.
- "grams_per_piece" is the typical edible weight of one piece, and 0 unless default_unit is "pcs".`

	readable = 1600 // pixels, enough to read small print
)

var barcodePattern = regexp.MustCompile(`^[0-9]{8,14}$`)

// Scanner finds out what a product is from its barcode, a photo or its name.
type Scanner struct {
	products *repo.Products
	facts    *foodfacts.Client
	gemini   *gemini.Client
	uploads  *Uploads
}

// NewScanner returns a Scanner service. Someone is waiting with the product in hand, so g should use fast models.
func NewScanner(products *repo.Products, facts *foodfacts.Client, g *gemini.Client, uploads *Uploads) *Scanner {
	return &Scanner{products: products, facts: facts, gemini: g, uploads: uploads}
}

// Barcode looks up a product by the digits of its barcode.
func (s *Scanner) Barcode(ctx context.Context, barcode string) (domain.ScanResult, error) {
	if known, err := s.known(ctx, barcode); err != nil || known != nil {
		return deref(known), err
	}
	found, err := s.lookUp(ctx, barcode)
	if errors.Is(err, domain.ErrNotFound) {
		return found, fmt.Errorf("%w: Open Food Facts does not know this barcode, take a photo of the nutrition table", domain.ErrNotFound)
	}
	return found, err
}

// Photo reads a photo of a barcode or a nutrition table. It tries, in this order: our own
// fridge, Open Food Facts, and Gemini.
func (s *Scanner) Photo(ctx context.Context, photo []byte) (domain.ScanResult, error) {
	img, err := images.Decode(photo)
	if err != nil {
		return domain.ScanResult{}, err
	}
	var facts domain.ScanResult
	barcode := images.Barcode(img)
	if barcode != "" {
		if known, err := s.known(ctx, barcode); err != nil || known != nil {
			return deref(known), err
		}
		facts, err = s.lookUp(ctx, barcode)
		if err == nil && facts.Draft.HasNutrition() {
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
	seen, err := s.ask(ctx, labelRules, "What is this product?", gemini.Attachment{MIME: "image/jpeg", Data: photo})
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
		if known, err := s.known(ctx, seen.Draft.Barcode); err != nil || known != nil {
			return deref(known), err
		}
	}
	return seen, nil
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
	product.StockStatus = domain.StockHave // scanned because it was bought again
	return &domain.ScanResult{ProductID: product.ID, Draft: product.ProductDraft, Source: product.Source}, nil
}

func (s *Scanner) lookUp(ctx context.Context, barcode string) (domain.ScanResult, error) {
	draft, picture, err := s.facts.Find(ctx, barcode)
	if err != nil {
		return domain.ScanResult{}, err
	}
	if picture != "" {
		data, err := s.facts.Picture(ctx, picture)
		if err == nil {
			draft.Image, err = s.uploads.Save(data)
		}
		if err != nil {
			slog.WarnContext(ctx, "product picture failed", "err", err)
		}
	}
	return domain.ScanResult{Draft: plausible(draft), Source: domain.SourceFacts}, nil
}

func (s *Scanner) ask(ctx context.Context, rules, question string, photo ...gemini.Attachment) (domain.ScanResult, error) {
	number, text := map[string]any{"type": "number"}, map[string]any{"type": "string"}
	var answer struct {
		domain.ProductDraft
		Found bool `json:"found"`
	}
	err := s.gemini.JSON(ctx, rules, question, map[string]any{
		"type": "object",
		"properties": map[string]any{
			"found": map[string]any{"type": "boolean"}, "name": text, "barcode": text,
			"category":     map[string]any{"type": "string", "enum": categories},
			"default_unit": map[string]any{"type": "string", "enum": []string{"g", "ml", "pcs"}},
			"kcal_100g":    number, "protein_100g": number, "fat_100g": number, "carbs_100g": number, "grams_per_piece": number,
		},
		"required": []string{
			"found", "name", "barcode", "category", "default_unit",
			"kcal_100g", "protein_100g", "fat_100g", "carbs_100g", "grams_per_piece",
		},
	}, &answer, photo...)
	if err != nil {
		return domain.ScanResult{}, err
	}
	if !answer.Found {
		return domain.ScanResult{}, fmt.Errorf("%w: no product recognised", domain.ErrInvalid)
	}
	answer.StockStatus = domain.StockHave
	return domain.ScanResult{Draft: plausible(answer.ProductDraft), Source: domain.SourceGemini}, nil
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
	if d.GramsPerPiece != nil && (*d.GramsPerPiece < 0.1 || *d.GramsPerPiece > 10000) {
		d.GramsPerPiece = nil
	}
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
