package domain

import (
	"regexp"
	"strconv"
	"strings"
)

// InPortions is for "1 portion" of a dish.
const InPortions = "portion"

// Had is how much of something a person had: a part of the whole, or an amount.
type Had struct {
	Percent float64 // 0 when they had an amount
	Amount  float64
	Unit    string // like those of a product, InPortions, or empty for a number alone
}

// Nothing reports whether somebody had none of it.
func (s Had) Nothing() bool { return s.Percent == 0 && s.Amount == 0 }

// Of says how many times an amount this is, and describes it for the diary. It is 0 when nobody can compare them, such as "200 g" with "2 pcs".
func (s Had) Of(amount Had) (times float64, text string) {
	if s.Percent > 0 {
		return s.Percent / 100, plain(s.Percent) + "%"
	}
	unit := s.Unit
	if unit == "" || unit == InPortions || unit == inPackages {
		unit = inPieces
	}
	text = strings.TrimSpace(plain(s.Amount) + " " + s.Unit)
	if unit == amount.Unit {
		return s.Amount / amount.Amount, text
	}
	grams, weighed := ProductDraft{}.Grams(s.Amount, unit)
	whole, known := ProductDraft{}.Grams(amount.Amount, amount.Unit)
	if weighed && known {
		return grams / whole, text
	}
	if weighed && amount.Unit == inPieces && amount.Amount == 1 { // "350 g" of a whole döner is the size of this one
		return 1, text
	}
	return 0, ""
}

var (
	parts = map[string]float64{
		"nothing": 0, "none": 0, "no": 0, "nichts": 0, "keine": 0, "ничего": 0,
		"all": 100, "all of it": 100, "everything": 100, "the whole": 100, "whole": 100, "alles": 100, "ganz": 100, "всё": 100, "все": 100,
		"half": 50, "half of it": 50, "a half": 50, "die hälfte": 50, "halb": 50, "половина": 50, "половину": 50,
		"a third": 100. / 3, "third": 100. / 3, "ein drittel": 100. / 3, "треть": 100. / 3, "a quarter": 25, "quarter": 25, "ein viertel": 25, "четверть": 25,
	}
	percentPattern  = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)\s*(?:%|percent|prozent|процент\p{L}*)`)
	fractionPattern = regexp.MustCompile(`^(\d+)\s*/\s*(\d+)\s*(\p{L}*)`)
	countPattern    = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)\s*(\p{L}*)`)
	portionWords    = regexp.MustCompile(`^(portion|serving|порци)`)
)

// ParseHad reads what somebody had of something, such as "100 g", "2 eggs", "50%", "1/3", "half" or "1 portion". It returns false when that does not say how much.
func ParseHad(text string) (Had, bool) {
	text = strings.Trim(strings.ToLower(strings.TrimSpace(text)), ".!~ ")
	if percent, ok := parts[text]; ok {
		return Had{Percent: percent}, true
	}
	if found := percentPattern.FindStringSubmatch(text); found != nil {
		percent, ok := decimal(found[1])
		return Had{Percent: percent}, ok
	}
	if found := fractionPattern.FindStringSubmatch(text); found != nil {
		over, _ := decimal(found[1])
		under, _ := decimal(found[2])
		if under == 0 {
			return Had{}, false
		}
		if found[3] == "" {
			return Had{Percent: 100 * over / under}, true
		}
		amount, unit, _ := ParseAmount("1 " + found[3])
		return Had{Amount: amount * over / under, Unit: unit}, unit != ""
	}
	if amount, unit, ok := ParseAmount(text); ok {
		return Had{Amount: amount, Unit: unit}, true
	}
	found := countPattern.FindStringSubmatch(text)
	if found == nil {
		return Had{}, false
	}
	count, ok := decimal(found[1])
	unit := inPieces // "2 slices"
	if portionWords.MatchString(found[2]) {
		unit = InPortions
	} else if amount, known, ok := ParseAmount(found[1] + " " + found[2]); ok { // "200 g of it"
		count, unit = amount, known
	}
	return Had{Amount: count, Unit: unit}, ok
}

func decimal(digits string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.Replace(digits, ",", ".", 1), 64)
	return v, err == nil
}
