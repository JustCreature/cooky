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

func TestMisspelled(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Falafel Bällchen", "Falafel B((allchen", true},
		{"Falafel Bällchen", "falafel ballchen", true},
		{"Weißkohl", "Weisskohl", true},
		{"Zitronenkuchen", "Zitronenkucken", true},
		{"Skyr Natur (Milbona)", "Skyr Natur Milbona", true},
		{"Joghurt", "Jogurt", false}, // six letters are too few to guess
		{"Eier Größe M", "Eier Größe L", false},
		{"Vollmilch 3,5 %", "Vollmilch 1,5 %", false},
		{"Butter", "Mutter", false},
		{"Paprika rot", "Paprika gelb", false},
		{"Zitronenkuchen", "Marmorkuchen", false},
		{"Hafermilch", "Vollmilch", false},
		{"Milch", "", false},
		{"(!)", "?", false},
	} {
		if domain.Misspelled(c.a, c.b) != c.want || domain.Misspelled(c.b, c.a) != c.want {
			t.Errorf("Misspelled(%q, %q) is not %t", c.a, c.b, c.want)
		}
	}
}
