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
		"oats":                    {domain.ProductDraft{Kcal: 372, Protein: 13.5, Fat: 7, Carbs: 58.7}, 85}, // 10 g fibre
		"water":                   {domain.ProductDraft{}, 85},
		"kJ typed as kcal":        {domain.ProductDraft{Kcal: 1556, Protein: 13.5, Fat: 7, Carbs: 58.7}, 60},
		"only the energy entered": {domain.ProductDraft{Kcal: 372}, 60},
	} {
		if got := domain.FactsOrigin(c.draft); *got.Confidence != c.sure || got.Source != domain.SourceFacts {
			t.Errorf("%s: %s %d, want %d", name, got.Source, *got.Confidence, c.sure)
		}
	}
}

func TestLabelOrigin(t *testing.T) {
	patties := domain.ProductDraft{Kcal: 203, Protein: 15.5, Fat: 10.4, Carbs: 11.6}
	rounded := domain.ProductDraft{Kcal: 210, Protein: 16, Fat: 10, Carbs: 12.1}
	other := domain.ProductDraft{Kcal: 240, Protein: 13, Fat: 14, Carbs: 15}
	broken := domain.ProductDraft{Kcal: 203, Protein: 15.5, Fat: 1, Carbs: 1.6}
	for name, c := range map[string]struct {
		label domain.ProductDraft
		read  int
		facts *domain.ProductDraft
		want  int
	}{
		"only the label":             {patties, 90, nil, 95},
		"both agree":                 {patties, 90, &rounded, 98},
		"they differ":                {patties, 97, &other, 80},
		"blurred":                    {patties, 70, &rounded, 70},
		"a digit was read wrong":     {broken, 97, nil, 60},
		"and the database is better": {broken, 97, &patties, 60},
	} {
		got := domain.LabelOrigin(c.label, c.read, c.facts)
		if *got.Confidence != c.want || got.Rank() == 3 != (c.want >= 80) {
			t.Errorf("%s: %d%% with rank %d, want %d%%", name, *got.Confidence, got.Rank(), c.want)
		}
	}
	tiny := domain.ProductDraft{Kcal: 2, Carbs: 0.1}
	if !tiny.Agrees(domain.ProductDraft{Kcal: 5, Protein: 0.4, Carbs: 0.5}) || tiny.Agrees(domain.ProductDraft{Kcal: 12}) {
		t.Error("tiny values are not compared like rounded ones")
	}
}
