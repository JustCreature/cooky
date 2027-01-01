package domain

import (
	"cmp"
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
	Word    string // what they have called a piece of it, such as "slice" or "plate". A slice is no whole pizza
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
	text = strings.TrimSpace(plain(s.Amount) + " " + cmp.Or(s.Word, s.Unit)) // "2 slices" have to stay that, or the next time they are two pizzas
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
	vessels         = regexp.MustCompile(`^(glass|cup|mug|bowl|plate|spoon|handful|scoop|bottle|can$|cans$|glas|gläs|tasse|becher|schüssel|schale|teller|löffel|handvoll|flasche|dose|стакан|чаш|кружк|тарел|миск|лож|горст|бутыл|банк)`)

	several = regexp.MustCompile(`\d.*(?:[,;+&]|\p{L})\s+\d+(?:[.,]\d+)?\s*\p{L}`) // "2 buns, 120 g of falafel"
	vague   = regexp.MustCompile(`^(bit|little|few|couple|lot|bisschen|wenig|paar|menge|немного|чуть|пар)`)

	// The words of a number at the beginning.
	numberWords = map[string]float64{
		"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "ein": 1, "eine": 1, "einen": 1, "zwei": 2, "drei": 3, "vier": 4, "один": 1, "одну": 1, "одна": 1, "два": 2, "две": 2, "три": 3,
		"half": 0.5, "halbe": 0.5, "halben": 0.5, "halber": 0.5, "пол": 0.5, "половина": 0.5, "половину": 0.5,
	}
)

// digits writes a number at the beginning as digits: "two eggs" are "2 eggs", and "half a pack" is "0.5 pack".
func digits(text string) string {
	first, rest, _ := strings.Cut(text, " ")
	number, ok := numberWords[first]
	if !ok {
		return text
	}
	if second, after, _ := strings.Cut(rest, " "); numberWords[second] == 1 || numberWords[second] == 0.5 { // "half a" or "a half"
		number, rest = min(number, numberWords[second]), after
	}
	return strings.TrimSpace(plain(number) + " " + rest)
}

// ParseHad reads what somebody had of something, such as "100 g", "2 eggs", "50%", "1/3", "half" or "1 portion". It returns false when that does not say how much.
func ParseHad(text string) (Had, bool) {
	text = strings.Trim(strings.ToLower(strings.TrimSpace(text)), ".!~ ")
	if percent, ok := parts[text]; ok {
		return Had{Percent: percent}, true
	}
	if several.MatchString(text) {
		return Had{}, false
	}
	text = digits(text)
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
	if found == nil || vague.MatchString(found[2]) {
		return Had{}, false
	}
	count, ok := decimal(found[1])
	unit, word := inPieces, found[2] // "2 slices"
	if portionWords.MatchString(found[2]) {
		unit, word = InPortions, ""
	} else if vessels.MatchString(found[2]) {
		unit = found[2] // nobody knows how much that is
	} else if amount, known, ok := ParseAmount(found[1] + " " + found[2]); ok { // "200 g of it"
		count, unit, word = amount, known, ""
	}
	if wholeOne.MatchString(word) {
		word = ""
	}
	return Had{Amount: count, Unit: unit, Word: word}, ok
}

var wholeOne = regexp.MustCompile(`^(whole|ganz|цел|of$|von$|big|small|large|medium|klein|groß|больш|маленьк)`)

var theRest = regexp.MustCompile(`^(?:the |den |der )?(?:rest|remaining|remainder|остальное|остаток)(?:$|[\s.!])`)

// Rest reads "the rest", next to the part that somebody else had of the same.
func Rest(text, other string) (Had, bool) {
	had, ok := ParseHad(other)
	return Had{Percent: 100 - had.Percent}, ok && had.Percent > 0 && had.Percent < 100 && theRest.MatchString(strings.ToLower(strings.TrimSpace(text)))
}

func decimal(digits string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.Replace(digits, ",", ".", 1), 64)
	return v, err == nil
}
