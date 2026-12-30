package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

const (
	// The first question goes through the fridge, the second one through the purchases.
	fridgeRule = `Which entry of the fridge is the same food as this purchase? A general entry such as "Milk" fits "Frische Vollmilch 3,5 %% (Weihenstephan)",
and the other way round, also in another language. Another kind of food, such as oat milk instead of milk, or another brand does not fit. The purchase: %s`
	listRule = `Which purchase is what this entry of the shopping list asks for? Another kind of food does not fit. The entry: %s`

	noMatch = "none"
	// sureMatch is how sure Gemini has to be. A product that is there twice is easier to notice than the milk that became oat milk.
	sureMatch = 0.6
)

// Matcher recognises things that the fridge or the shopping list know under another name.
type Matcher struct{ judge *gemini.Judge }

// NewMatcher returns a Matcher.
func NewMatcher(judge *gemini.Judge) *Matcher { return &Matcher{judge: judge} }

// purchase is what was bought. The barcode can be empty.
type purchase struct {
	name, barcode string
	recognised    bool // it is clear which product of the fridge it is, so only the shopping list matters
}

type match struct {
	product *domain.Product // nil when the fridge does not have it yet
	items   []int64         // of the shopping list
}

// match returns one match for each purchase. Gemini only suggests: what does not exist is dropped.
func (m *Matcher) match(ctx context.Context, bought []purchase, products []domain.Product, items []domain.ShoppingItem) ([]match, error) {
	matches := make([]match, len(bought))
	if len(bought) == 0 || len(products)+len(items) == 0 {
		return matches, nil
	}
	fridge, purchases := map[string]string{noMatch: "None of them"}, map[string]string{noMatch: "None of them"}
	for i, p := range products {
		fridge[fmt.Sprintf("product%d", i)] = inWords(p)
	}
	names := make([]string, len(bought))
	for i, b := range bought {
		names[i], purchases[fmt.Sprintf("purchase%d", i)] = b.name, b.name
	}
	questions := map[string]gemini.Choice{}
	for i, b := range bought {
		if len(products) > 0 && !b.recognised {
			questions[fmt.Sprintf("purchase%d", i)] = gemini.Choice{Question: fmt.Sprintf(fridgeRule, b.name), Options: fridge}
		}
	}
	for i, item := range items {
		questions[fmt.Sprintf("item%d", i)] = gemini.Choice{Question: fmt.Sprintf(listRule, item.Name), Options: purchases}
	}
	if len(questions) == 0 {
		return matches, nil
	}
	picks, err := m.judge.Choose(ctx, "A household has bought: "+strings.Join(names, "; "), questions)
	if err != nil {
		return matches, err
	}
	// picked returns the number of the option, or -1.
	picked := func(question, option string) int {
		if pick := picks[question]; pick.Confidence >= sureMatch {
			if n, err := strconv.Atoi(strings.TrimPrefix(pick.Option, option)); err == nil {
				return n
			}
		}
		return -1
	}
	for i, b := range bought {
		if at := picked(fmt.Sprintf("purchase%d", i), "product"); at >= 0 {
			// The fridge entry stays another product when its barcode says so.
			if code := products[at].Barcode; code == "" || b.barcode == "" || code == b.barcode {
				matches[i].product = &products[at]
			}
		}
	}
	for i, item := range items {
		if at := picked(fmt.Sprintf("item%d", i), "purchase"); at >= 0 {
			matches[at].items = append(matches[at].items, item.ID)
		}
	}
	return matches, nil
}
