package domain

import "testing"

func TestParseHad(t *testing.T) {
	for text, want := range map[string]Had{
		"100 g": {Amount: 100, Unit: "g"}, "1,5 l": {Amount: 1500, Unit: "ml"}, "2 pcs": {Amount: 2, Unit: "pcs"}, "1 pack": {Amount: 1, Unit: "pack"},
		"2 eggs": {Amount: 2, Unit: "pcs"}, "3 slices of it": {Amount: 3, Unit: "pcs"}, "200 g of it": {Amount: 200, Unit: "g"}, "300": {Amount: 300},
		"50%": {Percent: 50}, "33.3 %": {Percent: 33.3}, "60 percent of it": {Percent: 60}, "30 процентов": {Percent: 30}, "Half": {Percent: 50}, "all.": {Percent: 100},
		"1/4": {Percent: 25}, "1/2 l": {Amount: 500, Unit: "ml"}, "1 portion": {Amount: 1, Unit: InPortions}, "2 Portionen": {Amount: 2, Unit: InPortions},
		"0": {}, "0 g": {Unit: "g"}, "nothing": {}, "0%": {},
	} {
		if got, ok := ParseHad(text); !ok || got != want {
			t.Errorf("%q = %+v %t, want %+v", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "?", "some", "a bit", "1/0"} {
		if got, ok := ParseHad(text); ok {
			t.Errorf("%q = %+v, want nothing", text, got)
		}
	}
}
