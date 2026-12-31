package domain

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// MaxAmount of a product in its default unit. Whoever reads more than 100 kg on a label or in a message is mistaken.
const MaxAmount = 100_000

// lowShare is the part of a package that is left when a product runs low.
const lowShare = 0.25

var (
	amountPattern = regexp.MustCompile(`^` + printedAmount + `\.?$`)
	thousands     = regexp.MustCompile(`^[1-9]\d{0,2}[.,]\d{3}$`)
)

// printedAmount is an amount such as "400 g", "8 x 40 g" or "8 Stück à 40 g", in lower case.
const printedAmount = `(?:(\d+)\s*(?:stück|stk\.?|pcs|pieces)?\s*(?:[x×*]|à|je)\s*)?(\d+(?:[.,]\d+)?)\s*(\p{L}*)`

// unitNames maps what people and labels write to our units, and how many of them one is.
var unitNames = map[string]struct {
	unit   string
	factor float64
}{
	"g": {"g", 1}, "gr": {"g", 1}, "gramm": {"g", 1}, "kg": {"g", 1000}, "mg": {"g", 0.001},
	"ml": {"ml", 1}, "cl": {"ml", 10}, "dl": {"ml", 100}, "l": {"ml", 1000}, "liter": {"ml", 1000}, "litre": {"ml", 1000}, "liters": {"ml", 1000}, "litres": {"ml", 1000},
	"tbsp": {"tbsp", 1}, "tsp": {"tsp", 1},
	"pcs": {"pcs", 1}, "pc": {"pcs", 1}, "piece": {"pcs", 1}, "pieces": {"pcs", 1}, "stück": {"pcs", 1}, "stk": {"pcs", 1}, "шт": {"pcs", 1},
	"pack": {"pack", 1}, "packs": {"pack", 1}, "package": {"pack", 1}, "packages": {"pack", 1}, "packung": {"pack", 1}, "packungen": {"pack", 1},
	"уп": {"pack", 1}, "упаковка": {"pack", 1}, "упаковки": {"pack", 1}, "упаковок": {"pack", 1}, "пачка": {"pack", 1}, "пачки": {"pack", 1}, "пачек": {"pack", 1},
	"г": {"g", 1}, "кг": {"g", 1000}, "мл": {"ml", 1}, "л": {"ml", 1000},
	// People, and models that repeat their words, do not use the short ones.
	"gram": {"g", 1}, "grams": {"g", 1}, "kilo": {"g", 1000}, "kilos": {"g", 1000}, "kilogram": {"g", 1000}, "kilograms": {"g", 1000}, "kilogramm": {"g", 1000},
	"грамм": {"g", 1}, "грамма": {"g", 1}, "граммов": {"g", 1}, "килограмм": {"g", 1000}, "килограмма": {"g", 1000}, "литр": {"ml", 1000}, "литра": {"ml", 1000}, "литров": {"ml", 1000},
	"milliliter": {"ml", 1}, "milliliters": {"ml", 1}, "millilitre": {"ml", 1}, "millilitres": {"ml", 1}, "миллилитров": {"ml", 1},
	"tablespoon": {"tbsp", 1}, "tablespoons": {"tbsp", 1}, "teaspoon": {"tsp", 1}, "teaspoons": {"tsp", 1}, "esslöffel": {"tbsp", 1}, "teelöffel": {"tsp", 1},
	"stücke": {"pcs", 1}, "штука": {"pcs", 1}, "штуки": {"pcs", 1}, "штук": {"pcs", 1}, "packet": {"pack", 1}, "packets": {"pack", 1},
	"": {"", 1},
}

// ParseAmount reads an amount such as "200 g", "1,5 l", "2 pcs" or "2 x 500 g". The unit is empty for a number alone.
func ParseAmount(text string) (amount float64, unit string, ok bool) {
	parts := amountPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if parts == nil {
		return 0, "", false
	}
	times, amount, unit, ok := readAmount(parts)
	return max(times, 1) * amount, unit, ok
}

// readAmount reads what printedAmount has found. Times is 0 when there is no "8 x".
func readAmount(parts []string) (times, amount float64, unit string, ok bool) {
	known, ok := unitNames[parts[3]]
	digits := parts[2]
	if known.factor == 1 && known.unit != "" && thousands.MatchString(digits) { // "1.000 g" are a thousand, but "1.000 kg" is one
		digits = strings.NewReplacer(".", "", ",", "").Replace(digits)
	}
	amount, err := strconv.ParseFloat(strings.Replace(digits, ",", ".", 1), 64)
	if !ok || err != nil {
		return 0, 0, "", false
	}
	if parts[1] != "" {
		times, err = strconv.ParseFloat(parts[1], 64)
	}
	return times, amount * known.factor, known.unit, err == nil
}

// FormatAmount is the opposite, for people: 1500 g are "1.5 kg".
func FormatAmount(amount float64, unit string) string {
	if amount >= 1000 {
		switch unit {
		case "g":
			amount, unit = amount/1000, "kg"
		case "ml":
			amount, unit = amount/1000, "l"
		}
	}
	return plain(amount) + " " + unit
}

// plain shows at most two decimals.
func plain(v float64) string { return strconv.FormatFloat(hundredths(v), 'f', -1, 64) }

func hundredths(v float64) float64 { return math.Round(v*100) / 100 }

// InUnit converts an amount to the default unit of a product. It returns false when the weight of a piece, or what a package holds, is not known.
func (d ProductDraft) InUnit(amount float64, unit string) (float64, bool) {
	switch {
	case unit == d.DefaultUnit:
		return hundredths(amount), true
	case unit == inPackages && d.Package != nil:
		return hundredths(amount * *d.Package), true
	}
	grams, ok := d.Grams(amount, unit)
	if d.DefaultUnit != "pcs" || !ok {
		return hundredths(grams), ok
	}
	if d.GramsPerPiece == nil {
		return 0, false
	}
	return hundredths(grams / *d.GramsPerPiece), true
}

// Amount reads what somebody wrote about this product. "2" of something that is not counted are two packages.
func (d ProductDraft) Amount(text string) (float64, bool) {
	amount, ok := d.amount(text)
	if !ok || amount > MaxAmount {
		return 0, false
	}
	return amount, true
}

func (d ProductDraft) amount(text string) (float64, bool) {
	amount, unit, ok := ParseAmount(text)
	if !ok {
		return 0, false
	}
	if unit == "" && d.DefaultUnit == "pcs" {
		return amount, true
	}
	if unit != "" {
		if converted, ok := d.InUnit(amount, unit); ok {
			return converted, true
		}
	}
	if (unit == "" || unit == "pcs") && d.Package != nil {
		return amount * *d.Package, true
	}
	return 0, false
}

// Bought adds what was bought. Without an amount, nobody knows any more how much there is. An amount of 0 says that it was
// already counted.
func (d *ProductDraft) Bought(amount *float64) {
	d.Mark(StockHave)
	switch {
	case amount == nil:
		d.Quantity = nil
		return
	case *amount == 0:
		return
	}
	sum := *amount
	if d.Quantity != nil {
		sum += *d.Quantity
	}
	d.Measure(sum)
}

// Left is how much there is, as far as somebody knows.
func (d ProductDraft) Left() float64 {
	if d.Quantity == nil {
		return 0
	}
	return *d.Quantity
}

// Forget takes back what was counted before somebody knew better.
func (d *ProductDraft) Forget(counted float64) {
	if d.Quantity != nil && counted > 0 {
		d.Quantity = new(max(0, *d.Quantity-counted))
	}
}

// Use takes away what went into a dish or was eaten, and returns how many grams of that were there. Without a quantity there
// is nothing to calculate, and people decide about the level.
func (d *ProductDraft) Use(grams float64) (taken float64) {
	amount, ok := d.InUnit(grams, "g")
	if d.Quantity == nil || !ok || amount <= 0 {
		return 0
	}
	if taken = grams; amount > *d.Quantity {
		taken, _ = d.Grams(*d.Quantity, d.DefaultUnit)
	}
	d.TakeBack(amount)
	if d.StockStatus == StockHave && d.scarce() {
		d.StockStatus = StockLow
	}
	return taken
}

// Opened returns how much the packages held that somebody ate some grams from. The rest of the last one is still there. It is 0 when
// nobody knows what a package holds.
func (d ProductDraft) Opened(grams float64) float64 {
	amount, ok := d.InUnit(grams, "g")
	if d.Package == nil || !ok {
		return 0
	}
	return *d.Package * max(1, math.Ceil(hundredths(amount / *d.Package)))
}

// GiveBack undoes Use, also the level that follows from the quantity. More food never lowers the level.
func (d *ProductDraft) GiveBack(grams float64) {
	amount, ok := d.InUnit(grams, "g")
	if d.Quantity == nil || !ok || amount <= 0 {
		return
	}
	out, scarce := d.StockStatus == StockOut, d.scarce()
	d.Measure(*d.Quantity + amount)
	switch {
	case out && d.scarce():
		d.StockStatus = StockLow
	case scarce && !d.scarce():
		d.StockStatus = StockHave
	}
}

// scarce reports whether only a small part of a package is left.
func (d *ProductDraft) scarce() bool {
	return d.Quantity != nil && d.Package != nil && *d.Quantity <= *d.Package*lowShare
}

// TakeBack takes away an amount in the default unit, but never more than there is.
func (d *ProductDraft) TakeBack(amount float64) {
	if d.Quantity != nil {
		d.Measure(max(0, *d.Quantity-amount))
	}
}

// Measure records how much there is, in the default unit. Nothing means that the product is out.
func (d *ProductDraft) Measure(quantity float64) {
	quantity = hundredths(quantity)
	d.Quantity = &quantity
	switch {
	case quantity == 0:
		d.StockStatus = StockOut
	case d.StockStatus == StockOut:
		d.StockStatus = StockHave
	}
}

// Mark sets the level that a person sees. "Out" is a quantity, too, and after it "have" says nothing about how much.
func (d *ProductDraft) Mark(status string) {
	d.StockStatus = status
	switch {
	case d.Quantity == nil:
	case status == StockOut:
		d.Quantity = new(float64)
	case *d.Quantity == 0:
		d.Quantity = nil
	}
}

// Report records what somebody says is left: a level, a quantity, or both. Then the quantity counts.
func (d *ProductDraft) Report(level string, quantity *float64) {
	if level != "" {
		d.Mark(level)
	}
	if quantity != nil {
		d.Measure(*quantity)
	}
}

// Settle makes the level and the quantity agree after somebody has changed one of them. When both are new, the quantity counts.
func (d *ProductDraft) Settle(before *float64) {
	if d.Quantity != nil && (before == nil || *before != *d.Quantity) {
		d.Measure(*d.Quantity)
		return
	}
	d.Mark(d.StockStatus)
}

// Lacks returns how much is missing for an amount, as text such as "100 g". It is empty when there is enough. A known
// quantity decides. Otherwise the level does, and then everything is missing.
func (d ProductDraft) Lacks(i Ingredient) (missing string, enough bool) {
	if need, ok := d.InUnit(i.Amount, i.Unit); ok && d.Quantity != nil && i.Amount > 0 {
		if *d.Quantity >= need {
			return "", true
		}
		return FormatAmount(need-*d.Quantity, d.DefaultUnit), false
	}
	return i.Quantity(), d.StockStatus == StockHave
}

// Level describes the stock for prompts and messages, such as "low, 200 ml".
func (d ProductDraft) Level() string {
	if d.Quantity == nil || *d.Quantity == 0 {
		return d.StockStatus
	}
	return d.StockStatus + ", " + FormatAmount(*d.Quantity, d.DefaultUnit)
}
