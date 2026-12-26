package service

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

const matchRules = `A household has bought some products. Find out which entries of its fridge and its shopping list they are.
- "bought" is the number of the product.
- "fridge_id" is the fridge entry for the same thing, or 0. A general entry such as "Milk" fits "Frische Vollmilch 3,5 % (Weihenstephan)",
  and the other way round, also in another language. Something else, such as oat milk, or another brand does not fit.
- "list_ids" are the entries of the shopping list that the product covers. It is empty when there are none.
Leave out products that match nothing.`

// Matcher recognises things that the fridge or the shopping list know under another name.
type Matcher struct{ gemini *gemini.Client }

// NewMatcher returns a Matcher.
func NewMatcher(g *gemini.Client) *Matcher { return &Matcher{gemini: g} }

// purchase is what was bought. The barcode can be empty.
type purchase struct{ name, barcode string }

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
	type entry struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	question := struct {
		Bought []entry `json:"bought"`
		Fridge []entry `json:"fridge"`
		List   []entry `json:"list"`
	}{Fridge: []entry{}, List: []entry{}}
	for i, b := range bought {
		question.Bought = append(question.Bought, entry{int64(i), b.name})
	}
	for _, p := range products {
		question.Fridge = append(question.Fridge, entry{p.ID, p.Name})
	}
	for _, i := range items {
		question.List = append(question.List, entry{i.ID, i.Name})
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return matches, err
	}
	var answer struct {
		Matches []struct {
			Bought   int     `json:"bought"`
			FridgeID int64   `json:"fridge_id"`
			ListIDs  []int64 `json:"list_ids"`
		} `json:"matches"`
	}
	integer := map[string]any{"type": "integer"}
	schema := object(map[string]any{"matches": list(object(map[string]any{
		"bought": integer, "fridge_id": integer, "list_ids": list(integer),
	}, "bought", "fridge_id", "list_ids"))}, "matches")
	if err := m.gemini.JSON(ctx, matchRules, string(raw), schema, &answer); err != nil {
		return matches, err
	}
	for _, found := range answer.Matches {
		if found.Bought < 0 || found.Bought >= len(bought) {
			continue
		}
		to := &matches[found.Bought]
		if at := slices.IndexFunc(products, func(p domain.Product) bool { return p.ID == found.FridgeID }); at >= 0 {
			// The fridge entry stays another product when its barcode says so.
			if code, own := products[at].Barcode, bought[found.Bought].barcode; code == "" || own == "" || code == own {
				to.product = &products[at]
			}
		}
		for _, id := range found.ListIDs {
			if slices.ContainsFunc(items, func(i domain.ShoppingItem) bool { return i.ID == id }) {
				to.items = append(to.items, id)
			}
		}
	}
	return matches, nil
}
