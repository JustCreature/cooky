package domain_test

import (
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func TestBlend(t *testing.T) {
	type part struct {
		kcal float64
		domain.Origin
	}
	unknown := domain.Origin{Source: domain.SourceEstimate}
	for name, c := range map[string]struct {
		parts  []part
		source string
		sure   int // -1 when not known
	}{
		"nothing":                       {nil, "manual", -1},
		"one source stays":              {[]part{{100, domain.From("off", 95)}, {300, domain.From("off", 75)}}, "off", 80},
		"salt does not count":           {[]part{{0, domain.From("estimate", 10)}, {50, domain.From("manual", 100)}}, "manual", 100},
		"a glass of water":              {[]part{{0, domain.From("off", 95)}}, "off", 95},
		"water, then tea":               {[]part{{0, domain.From("manual", 100)}, {0, domain.From("estimate", 60)}}, "mixed", 80},
		"tea, then water":               {[]part{{0, domain.From("estimate", 60)}, {0, domain.From("manual", 100)}}, "mixed", 80},
		"water that nobody rated":       {[]part{{0, domain.From("manual", 100)}, {0, domain.Origin{Source: "shopping"}}}, "mixed", -1},
		"unknown makes all unknown":     {[]part{{1, unknown}, {500, domain.From("manual", 100)}}, "mixed", -1},
		"a mixed dish and another food": {[]part{{100, domain.From("mixed", 60)}, {100, domain.From("off", 90)}}, "mixed", 75},
	} {
		var blend domain.Blend
		for _, p := range c.parts {
			blend.Add(p.kcal, p.Origin)
		}
		got, sure := blend.Origin(), -1
		if got.Confidence != nil {
			sure = *got.Confidence
		}
		if got.Source != c.source || sure != c.sure {
			t.Errorf("%s: %s %d, want %s %d", name, got.Source, sure, c.source, c.sure)
		}
	}
}

func TestFactsOrigin(t *testing.T) {
	for name, c := range map[string]struct {
		draft domain.ProductDraft
		sure  int
	}{
		"oats":                    {domain.ProductDraft{Kcal: 372, Protein: 13.5, Fat: 7, Carbs: 58.7}, 95}, // 10 g fibre
		"water":                   {domain.ProductDraft{}, 95},
		"kJ typed as kcal":        {domain.ProductDraft{Kcal: 1556, Protein: 13.5, Fat: 7, Carbs: 58.7}, 60},
		"only the energy entered": {domain.ProductDraft{Kcal: 372}, 60},
	} {
		if got := domain.FactsOrigin(c.draft); *got.Confidence != c.sure || got.Source != domain.SourceFacts {
			t.Errorf("%s: %s %d, want %d", name, got.Source, *got.Confidence, c.sure)
		}
	}
}
