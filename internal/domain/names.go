package domain

import (
	"regexp"
	"strings"
	"unicode"
)

// NameKey is the same for names that differ only in capitals and spaces. SQLite can do that only for English.
func NameKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }

var inBrackets = regexp.MustCompile(`^(.+?)\s*\(([^()]+)\)$`)

// Fulfils reports whether a product with this name is what a recipe or the shopping list calls wanted. That may have the
// name on the package in brackets, and the product its brand: "Magerquark (Milbona)" is "Curd cheese (Magerquark)".
func Fulfils(product, wanted string) bool {
	if NameKey(product) == NameKey(wanted) {
		return true
	}
	parts := inBrackets.FindStringSubmatch(strings.TrimSpace(wanted))
	if parts == nil {
		return false
	}
	if branded := inBrackets.FindStringSubmatch(strings.TrimSpace(product)); branded != nil && NameKey(branded[1]) == NameKey(parts[2]) {
		return true
	}
	return NameKey(product) == NameKey(parts[2])
}

var umlauts = strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss", "é", "e", "è", "e", "ё", "е")

// Misspelled reports whether two names are the same apart from a few letters. Models break umlauts: "Falafel B((allchen" was a new ingredient next to
// "Falafel Bällchen". Short words and numbers have to be the same, because eggs of size M are not those of size L, and milk with 1.5 % is not the one with 3.5 %.
func Misspelled(a, b string) bool {
	words := func(name string) []string {
		return strings.FieldsFunc(umlauts.Replace(strings.ToLower(name)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	x, y := words(a), words(b)
	if len(x) == 0 || len(y) == 0 || strings.Join(x, "") == strings.Join(y, "") {
		return len(x) > 0 && len(y) > 0
	}
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] && (strings.ContainsAny(x[i]+y[i], "0123456789") || edits([]rune(x[i]), []rune(y[i])) > min(len([]rune(x[i])), len([]rune(y[i])))/7) {
			return false
		}
	}
	return true
}

// edits is how many letters somebody has to change, add or remove to make one word of another.
func edits(a, b []rune) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i, letter := range a {
		before := row[0]
		row[0] = i + 1
		for j, other := range b {
			change := before
			if letter != other {
				change++
			}
			before = row[j+1]
			row[j+1] = min(change, row[j]+1, before+1)
		}
	}
	return row[len(b)]
}
