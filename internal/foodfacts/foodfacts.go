// Package foodfacts is a client for Open Food Facts, a free product database with good coverage of German supermarkets.
package foodfacts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/journal"
)

const (
	domainName = "openfoodfacts.org" // pictures are on "images." or "static."
	maxBytes   = 5 << 20
	// Without "quantity", the answer has no product_quantity either.
	fields = "product_name,product_name_de,brands,categories_tags,nutriments,image_front_url,quantity,product_quantity,product_quantity_unit,serving_size"

	// A quantity without a unit is in g or ml when it is between these. "6" can be six bottles, and "1.5" kilograms.
	leastBare, mostBare = 20, 5000
)

// Client looks up products.
type Client struct {
	HTTP    *http.Client
	BaseURL string
}

type product struct {
	Name       string   `json:"product_name"`
	NameDE     string   `json:"product_name_de"`
	Brands     string   `json:"brands"`
	Categories []string `json:"categories_tags"`
	Image      string   `json:"image_front_url"`
	Printed    string   `json:"quantity"`         // as volunteers have typed it, such as "320 g (8 x 40 g)" or "750"
	Quantity   any      `json:"product_quantity"` // a number, or a text with one, and often missing
	Unit       string   `json:"product_quantity_unit"`
	Serving    string   `json:"serving_size"`
	Nutriments struct {
		Kcal    *float64 `json:"energy-kcal_100g"`
		KJ      *float64 `json:"energy-kj_100g"`
		Protein float64  `json:"proteins_100g"`
		Fat     float64  `json:"fat_100g"`
		Carbs   float64  `json:"carbohydrates_100g"`
		Fiber   any      `json:"fiber_100g"` // often missing
	} `json:"nutriments"`
}

// Found is a product of the database.
type Found struct {
	Draft     domain.ProductDraft
	Picture   string // address, empty when there is none
	Nutrition bool   // false when volunteers have only entered the name; all values are then 0
}

// Find returns the product with this barcode.
func (c *Client) Find(ctx context.Context, barcode string) (Found, error) {
	data, err := c.get(ctx, c.BaseURL+"/api/v2/product/"+url.PathEscape(barcode)+".json?fields="+fields)
	journal.Write(ctx, journal.Facts, "barcode", barcode, "answer", journal.JSON(data), "error", err)
	if err != nil {
		return Found{}, err
	}
	var answer struct {
		Status  int     `json:"status"`
		Product product `json:"product"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return Found{}, fmt.Errorf("open food facts: %w", err)
	}
	draft := answer.Product.draft()
	if answer.Status != 1 || draft.Name == "" {
		return Found{}, domain.ErrNotFound
	}
	draft.Barcode = barcode
	energy := answer.Product.Nutriments
	return Found{Draft: draft, Picture: answer.Product.Image, Nutrition: energy.Kcal != nil || energy.KJ != nil}, nil
}

func (p product) draft() domain.ProductDraft {
	d := domain.ProductDraft{
		Name: strings.TrimSpace(p.NameDE), Category: category(p.Categories), StockStatus: domain.StockHave, DefaultUnit: "g",
		Protein: p.Nutriments.Protein, Fat: p.Nutriments.Fat, Carbs: p.Nutriments.Carbs,
	}
	if d.Name == "" {
		d.Name = strings.TrimSpace(p.Name)
	}
	if fiber, err := strconv.ParseFloat(fmt.Sprint(p.Nutriments.Fiber), 64); err == nil && fiber >= 0 {
		d.Fiber, d.FiberSource = &fiber, domain.SourceFacts
	}
	brand, _, _ := strings.Cut(p.Brands, ",")
	if brand = strings.TrimSpace(brand); brand != "" && d.Name != "" && !strings.Contains(strings.ToLower(d.Name), strings.ToLower(brand)) {
		d.Name += " (" + brand + ")"
	}
	if p.Unit == "ml" || p.Unit == "l" || p.Unit == "cl" || p.Unit == "" && slices.Contains(p.Categories, "en:beverages") {
		d.DefaultUnit = "ml"
	}
	p.measure(&d)
	switch {
	case p.Nutriments.Kcal != nil:
		d.Kcal = *p.Nutriments.Kcal
	case p.Nutriments.KJ != nil:
		d.Kcal = *p.Nutriments.KJ / 4.184
	}
	return d
}

// measure reads how much a package holds. What volunteers have typed also says how many pieces there are.
func (p product) measure(d *domain.ProductDraft) {
	d.ReadPackage(p.Printed)
	if d.Package == nil && d.Pieces == nil {
		// What the entry says without a unit is in g or ml.
		if amount, ok := d.Amount(strings.TrimSpace(fmt.Sprint(p.Quantity, " ", cmp.Or(p.Unit, d.DefaultUnit)))); ok && amount >= domain.LeastPackage {
			d.Package = &amount
		} else if amount, unit, ok := domain.ParseAmount(p.Printed); ok && unit == "" && amount >= leastBare && amount <= mostBare {
			d.Package = &amount
		}
	}
	// A serving is often a piece, but just as often 100 g, so it counts only when it says that itself: "1 Stück (40 g)".
	one := domain.ProductDraft{DefaultUnit: "g"}
	if one.ReadPackage(p.Serving); d.GramsPerPiece == nil && one.Pieces != nil && one.GramsPerPiece != nil {
		d.GramsPerPiece = one.GramsPerPiece
		d.SettlePackage(nil)
		if d.Pieces != nil && math.Abs(*d.Pieces-math.Round(*d.Pieces)) > 0.1 { // half a piece in a package: one of the numbers is wrong
			d.Pieces, d.GramsPerPiece = nil, nil
		}
	}
}

// category maps their thousands of categories to ours. The first match wins.
func category(tags []string) string {
	for _, rule := range []struct{ tag, category string }{
		{"en:frozen-foods", "frozen"},
		{"en:breads", "bakery"},
		{"en:meats", "protein"},
		{"en:fishes", "protein"},
		{"en:seafood", "protein"},
		{"en:eggs", "protein"},
		{"en:tofu", "protein"},
		{"en:meat-alternatives", "protein"},
		{"en:dairies", "dairy"},
		{"en:fresh-vegetables", "produce"},
		{"en:fresh-fruits", "produce"},
	} {
		if slices.Contains(tags, rule.tag) {
			return rule.category
		}
	}
	return "pantry"
}

// Picture downloads a product picture. Only addresses of Open Food Facts are accepted.
func (c *Client) Picture(ctx context.Context, address string) ([]byte, error) {
	return c.get(ctx, address)
}

// trusted refuses addresses that do not belong to Open Food Facts.
func (c *Client) trusted(target *url.URL) error {
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return err
	}
	if target.Scheme == base.Scheme && target.Host == base.Host {
		return nil
	}
	if target.Scheme == "https" && (target.Host == domainName || strings.HasSuffix(target.Host, "."+domainName)) {
		return nil
	}
	return fmt.Errorf("unexpected host %q", target.Host)
}

func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if err := c.trusted(req.URL); err != nil {
		return nil, fmt.Errorf("open food facts: %w", err)
	}
	client := *c.HTTP // the original is shared with other services
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return c.trusted(next.URL)
	}
	req.Header.Set("User-Agent", "KitchenHub/1.0") // they block clients without a name
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("open food facts: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return nil, domain.ErrNotFound
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open food facts: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("open food facts: %w", err)
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("open food facts: answer is larger than %d bytes", maxBytes)
	}
	return data, nil
}
