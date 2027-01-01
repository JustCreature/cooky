package domain

import "testing"

func TestParseHad(t *testing.T) {
	for text, want := range map[string]Had{
		"100 g": {Amount: 100, Unit: "g"}, "1,5 l": {Amount: 1500, Unit: "ml"}, "2 pcs": {Amount: 2, Unit: "pcs"}, "1 pack": {Amount: 1, Unit: "pack"},
		"2 eggs": {Amount: 2, Unit: "pcs", Word: "eggs"}, "3 slices of it": {Amount: 3, Unit: "pcs", Word: "slices"}, "1 whole one": {Amount: 1, Unit: "pcs"}, "200 g of it": {Amount: 200, Unit: "g"}, "300": {Amount: 300},
		"50%": {Percent: 50}, "33.3 %": {Percent: 33.3}, "60 percent of it": {Percent: 60}, "30 процентов": {Percent: 30}, "Half": {Percent: 50}, "all.": {Percent: 100},
		"1/4": {Percent: 25}, "1/2 l": {Amount: 500, Unit: "ml"}, "1 portion": {Amount: 1, Unit: InPortions}, "2 Portionen": {Amount: 2, Unit: InPortions},
		"100 grams": {Amount: 100, Unit: "g"}, "150 Gramm": {Amount: 150, Unit: "g"}, "100 грамм": {Amount: 100, Unit: "g"}, "0.5 litre": {Amount: 500, Unit: "ml"},
		"half a litre": {Amount: 500, Unit: "ml"}, "two": {Amount: 2}, "a pack": {Amount: 1, Unit: "pack"}, "half a döner": {Amount: 0.5, Unit: "pcs", Word: "döner"}, "eine halbe Packung": {Amount: 0.5, Unit: "pack"},
		"2 glasses": {Amount: 2, Unit: "glasses", Word: "glasses"}, "a bowl of it": {Amount: 1, Unit: "bowl", Word: "bowl"}, "two tablespoons": {Amount: 2, Unit: "tbsp"},
		"0": {}, "0 g": {Unit: "g"}, "nothing": {}, "0%": {},
	} {
		if got, ok := ParseHad(text); !ok || got != want {
			t.Errorf("%q = %+v %t, want %+v", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "?", "some", "a bit", "1/0", "2 pcs Burger Buns, 120 g Falafel", "100 g and 2 eggs"} {
		if got, ok := ParseHad(text); ok {
			t.Errorf("%q = %+v, want nothing", text, got)
		}
	}
}

func TestRest(t *testing.T) {
	for _, c := range []struct {
		text, other string
		want        float64
	}{{"the rest", "60%", 40}, {"Rest", "a quarter", 75}, {"den Rest.", "30 Prozent", 70}, {"остальное", "половину", 50}, {"the rest", "100 g", 0}, {"the rest", "all", 0}, {"the rest", "", 0}, {"restaurant", "50%", 0}} {
		if got, ok := Rest(c.text, c.other); ok != (c.want > 0) || ok && got.Percent != c.want {
			t.Errorf("Rest(%q, %q) = %+v %t, want %g%%", c.text, c.other, got, ok, c.want)
		}
	}
}
