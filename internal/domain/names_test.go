package domain_test

import (
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func TestFulfils(t *testing.T) {
	for _, c := range []struct {
		product, wanted string
		want            bool
	}{
		{" ЯЙЦА ", "яйца", true},
		{"Äpfel", "äpfel", true},
		{"Magerquark", "Curd cheese (Magerquark)", true},
		{"magerquark (Milbona)", "Curd cheese (Magerquark)", true},
		{"Curd cheese (Skyr)", "Curd cheese (Magerquark)", false},
		{"Paprika (edelsüß)", "Paprika", false}, // the powder is not the vegetable
		{"Gouda (Milbona)", "Cheese (Milbona)", false},
		{"Magerquark", "Magerquark mit Früchten (Milbona)", false},
	} {
		if got := domain.Fulfils(c.product, c.wanted); got != c.want {
			t.Errorf("Fulfils(%q, %q) = %t", c.product, c.wanted, got)
		}
	}
}
