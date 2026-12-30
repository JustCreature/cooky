package domain_test

import (
	"fmt"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func TestAmounts(t *testing.T) {
	flour := domain.ProductDraft{DefaultUnit: "g", Package: new(500.0)}
	buns := domain.ProductDraft{DefaultUnit: "g", Package: new(300.0), GramsPerPiece: new(50.0)}
	eggs := domain.ProductDraft{DefaultUnit: "pcs", GramsPerPiece: new(60.0), Package: new(10.0)}
	milk := domain.ProductDraft{DefaultUnit: "ml"}
	for _, c := range []struct {
		product domain.ProductDraft
		text    string
		want    string
	}{
		{flour, "200 g", "200"},
		{flour, "1,5 kg", "1500"},
		{flour, " 1.5KG ", "1500"},
		{flour, "2 tbsp", "30"},
		{flour, "2", "1000"},
		{flour, "2 pcs", "1000"}, // packages
		{flour, "2 packs", "1000"},
		{buns, "2 pcs", "100"}, // because it is known what one weighs
		{buns, "2", "600"},
		{buns, "1 Packung", "300"},
		{eggs, "2 pack", "20"},
		{eggs, "6", "6"},
		{eggs, "6 Stück", "6"},
		{eggs, "120 g", "2"},
		{eggs, "10 шт.", "10"},
		{milk, "2 l", "2000"},
		{milk, "33cl", "330"},
		{milk, "2", "-"},
		{milk, "2 pcs", "-"},
		{milk, "2 packages", "-"},
		{milk, "some", "-"},
		{milk, "", "-"},
		{milk, "-1 l", "-"},
		{milk, "2 bottles", "-"},
		{milk, "1.000,5 l", "-"},
	} {
		got := "-"
		if amount, ok := c.product.Amount(c.text); ok {
			got = fmt.Sprint(amount)
		}
		if got != c.want {
			t.Errorf("%q of %s = %s, want %s", c.text, c.product.DefaultUnit, got, c.want)
		}
	}
	for want, amount := range map[string]float64{"1.5 kg": 1500, "999.5 g": 999.5, "1.23 kg": 1234.4, "0 g": 0} {
		if got := domain.FormatAmount(amount, "g"); got != want {
			t.Errorf("%v g = %q, want %q", amount, got, want)
		}
	}
}

func TestStockAndQuantityAgree(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	start := func(level string, quantity *float64) domain.ProductDraft {
		return domain.ProductDraft{DefaultUnit: "g", StockStatus: level, Quantity: quantity, Package: ptr(500)}
	}
	for name, c := range map[string]struct {
		before domain.ProductDraft
		change func(*domain.ProductDraft)
		want   string
	}{
		"bought":                       {start("low", ptr(100)), func(d *domain.ProductDraft) { d.Bought(ptr(500)) }, "have, 600 g"},
		"bought, was out":              {start("out", ptr(0)), func(d *domain.ProductDraft) { d.Bought(ptr(500)) }, "have, 500 g"},
		"bought, nobody knows":         {start("low", ptr(100)), func(d *domain.ProductDraft) { d.Bought(nil) }, "have"},
		"counted already":              {start("low", nil), func(d *domain.ProductDraft) { d.Bought(ptr(0)) }, "have"},
		"used a part":                  {start("have", ptr(500)), func(d *domain.ProductDraft) { d.Use(200) }, "have, 300 g"},
		"used most":                    {start("have", ptr(500)), func(d *domain.ProductDraft) { d.Use(380) }, "low, 120 g"},
		"used everything and more":     {start("have", ptr(500)), func(d *domain.ProductDraft) { d.Use(700) }, "out"},
		"used an unknown quantity":     {start("have", nil), func(d *domain.ProductDraft) { d.Use(700) }, "have"},
		"not used after all":           {start("low", ptr(100)), func(d *domain.ProductDraft) { d.GiveBack(200) }, "have, 300 g"},
		"not all of it used":           {start("out", ptr(0)), func(d *domain.ProductDraft) { d.GiveBack(50) }, "low, 50 g"},
		"back, nobody knows":           {start("low", nil), func(d *domain.ProductDraft) { d.GiveBack(50) }, "low"},
		"back, but a person said low":  {start("low", ptr(300)), func(d *domain.ProductDraft) { d.GiveBack(50) }, "low, 350 g"},
		"back, still not much":         {start("have", ptr(50)), func(d *domain.ProductDraft) { d.GiveBack(30) }, "have, 80 g"},
		"marked as out":                {start("have", ptr(500)), func(d *domain.ProductDraft) { d.Mark("out") }, "out"},
		"there is some after all":      {start("out", ptr(0)), func(d *domain.ProductDraft) { d.Mark("have") }, "have"},
		"measured":                     {start("out", ptr(0)), func(d *domain.ProductDraft) { d.Measure(250) }, "have, 250 g"},
		"form: only the level changed": {start("out", ptr(300)), func(d *domain.ProductDraft) { d.Settle(ptr(300)) }, "out"},
		"form: the quantity changed":   {start("out", ptr(300)), func(d *domain.ProductDraft) { d.Settle(ptr(0)) }, "have, 300 g"},
	} {
		c.change(&c.before)
		if got := c.before.Level(); got != c.want {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}
