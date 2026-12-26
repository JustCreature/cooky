package domain

import (
	"regexp"
	"strings"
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
