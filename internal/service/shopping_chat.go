package service

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

const shoppingRules = `Update a household's shopping list and fridge from a chat message. You get both as JSON.
Everything that the message says was bought belongs in exactly one of these three:
- "bought_ids": ids from "list" that were bought. "Bought everything except lemon" means every id except the lemons.
  Match by meaning and across languages: "Eier" are "Eggs". Only use ids that are in the list.
- "restock": ids from "fridge" of what was bought and is not in the list. Match by meaning and across languages, too: "eggs" are
  "Bio-Eier Freiland (Alnatura)", but oat milk is not milk. Only use ids that are in the fridge. "quantity" is how much was bought.
- "bought_extra": what was bought and is in neither. "I bought milk" with an empty list and an empty fridge means milk.
And what else the message says:
- "add": things that they still have to buy and that are not in the list yet, because they ask for it or because it ran out:
  "we are out of milk" means milk, also when the fridge does not know it. Never something that was just bought.
- "stock": fridge products whose level the message changes, for example "we are out of milk" (out) or "little rice left" (low).
  "quantity" is how much is left: "300 g rice left" means "300 g", and the level is "have" unless they say that it is little.
A quantity is a number with g, kg, ml, l, pcs or pack, such as "2 l" or "3 pack", and empty when the message does not say how much.
Never guess: leave a field empty when the message says nothing about it.
`

// UpdateShopping applies a report such as "bought everything except lemon" to the shopping list and the fridge.
func (s *Assistant) UpdateShopping(ctx context.Context, message string) (domain.ShoppingUpdate, error) {
	done := domain.ShoppingUpdate{}
	list, err := s.fridge.stillNeeded(ctx)
	if err != nil {
		return done, err
	}
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return done, err
	}
	naming, err := s.settings.goodsRules(ctx)
	if err != nil {
		return done, err
	}
	question, err := shoppingQuestion(message, list, products)
	if err != nil {
		return done, err
	}
	var plan shoppingPlan
	if err := s.quick.JSON(ctx, shoppingRules+naming, question, shoppingSchema(), &plan); err != nil {
		return done, err
	}
	return s.fridge.shop(ctx, plan, list, products)
}

// shoppingPlan is what somebody has reported about goods, with the ids of the shopping list and of the fridge.
type shoppingPlan struct {
	Bought  []int64       `json:"bought_ids"`
	Restock []stockReport `json:"restock"`
	Extra   []wantedGoods `json:"bought_extra"`
	Add     []wantedGoods `json:"add"`
	Stock   []stockReport `json:"stock"`
}

type stockReport struct {
	ID       int64  `json:"id"`
	Level    string `json:"level"` // only of stock
	Quantity string `json:"quantity"`
}

type wantedGoods struct {
	Name     string `json:"name"`
	Quantity string `json:"quantity"`
	Category string `json:"category"`
	product  *int64 // when somebody knows it already
}

// shop does what somebody has reported. The list has only what is still needed.
func (s *Fridge) shop(ctx context.Context, plan shoppingPlan, list []domain.ShoppingItem, products []domain.Product) (domain.ShoppingUpdate, error) {
	done := domain.ShoppingUpdate{Counted: map[int64]float64{}}
	var err error
	// Gemini only suggests. Ids that do not exist are dropped instead of failing the whole message, and
	// something that it puts into several fields counts once.
	bought := map[string]bool{} // by name, because some of it is not in the fridge yet
	buy := func(name string) bool {
		if bought[nameKey(name)] {
			return false
		}
		bought[nameKey(name)] = true
		done.Bought = append(done.Bought, name)
		return true
	}
	var ids []int64
	for _, item := range list {
		if !slices.Contains(plan.Bought, item.ID) {
			continue
		}
		ids = append(ids, item.ID)
		buy(item.Name)
		for _, p := range products {
			if item.ProductID != nil && *item.ProductID == p.ID { // it can have another name, such as "Eier"
				bought[nameKey(p.Name)] = true
			}
		}
	}
	if len(ids) > 0 {
		if err := s.Buy(ctx, ids...); err != nil {
			return done, err
		}
	}
	restock := map[int64]string{} // what was said about how much
	for _, r := range plan.Restock {
		restock[r.ID] = r.Quantity
	}
	var unknown []domain.ProductDraft
	for _, extra := range plan.Extra {
		draft := domain.ProductDraft{Name: extra.Name, Category: extra.Category, StockStatus: domain.StockHave}
		if amount, unit, ok := domain.ParseAmount(extra.Quantity); ok && (unit == "g" || unit == "ml") {
			draft.DefaultUnit, draft.Quantity = unit, &amount
		}
		draft = plausible(draft)
		if p := findProduct(products, draft.Name); p != nil {
			restock[p.ID] = cmp.Or(restock[p.ID], extra.Quantity)
		} else if draft.Name != "" {
			unknown = append(unknown, draft)
		}
	}
	for _, p := range products {
		if amount, ok := restock[p.ID]; ok && buy(p.Name) {
			if done.Counted[p.ID], err = s.Restock(ctx, p.ID, amount); err != nil {
				return done, err
			}
		}
		changed := false
		for _, change := range plan.Stock {
			// "We were out of milk, so I got some": what was just bought is not empty.
			if change.ID != p.ID || bought[nameKey(p.Name)] || !slices.Contains([]string{domain.StockHave, domain.StockLow, domain.StockOut}, change.Level) {
				continue
			}
			var left *float64
			if amount, ok := p.Amount(change.Quantity); ok && change.Level != domain.StockOut {
				left = &amount
			}
			if err := s.SetStock(ctx, p.ID, change.Level, left); err != nil {
				return done, err
			}
			p.Report(change.Level, left)
			changed = true
		}
		if changed {
			done.Stock = append(done.Stock, p.Name+": "+p.Level())
		}
	}
	for _, draft := range unknown {
		if !buy(draft.Name) {
			continue
		}
		product, err := s.AddProduct(ctx, draft, domain.Origin{Source: domain.SourceShopping})
		if err != nil {
			return done, err
		}
		done.Counted[product.ID] = draft.Left()
	}
	for _, item := range plan.Add {
		name := plausible(domain.ProductDraft{Name: item.Name, Category: item.Category})
		if p := findProduct(products, name.Name); name.Name == "" || bought[nameKey(name.Name)] || p != nil && bought[nameKey(p.Name)] {
			continue // it is at home now
		}
		if err := s.AddToList(ctx, domain.ShoppingItem{Name: name.Name, Quantity: item.Quantity, StoreCategory: name.Category, ProductID: item.product}); err != nil {
			return done, err
		}
		done.Added = append(done.Added, name.Name)
	}
	list, err = s.stillNeeded(ctx)
	for _, item := range list {
		if !slices.Contains(done.Left, item.Name) { // two recipes can need the same
			done.Left = append(done.Left, item.Name)
		}
	}
	return done, err
}

// stillNeeded is the shopping list without what was bought.
func (s *Fridge) stillNeeded(ctx context.Context) ([]domain.ShoppingItem, error) {
	list, err := s.ShoppingList(ctx)
	return slices.DeleteFunc(list, func(i domain.ShoppingItem) bool { return i.IsBought }), err
}

func shoppingQuestion(message string, list []domain.ShoppingItem, products []domain.Product) (string, error) {
	type entry struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Info string `json:"info,omitempty"`
	}
	data := struct {
		List    []entry `json:"list"`
		Fridge  []entry `json:"fridge"`
		Message string  `json:"message"`
	}{Message: message}
	for _, i := range list {
		data.List = append(data.List, entry{i.ID, i.Name, i.Quantity})
	}
	for _, p := range products {
		data.Fridge = append(data.Fridge, entry{p.ID, p.Name, p.Level()})
	}
	raw, err := json.Marshal(data)
	return string(raw), err
}

func shoppingSchema() map[string]any {
	ids := list(map[string]any{"type": "integer"})
	wanted := list(object(map[string]any{
		"name": text(), "quantity": text(), "category": choice(categories...),
	}, "name", "quantity", "category"))
	return object(map[string]any{
		"bought_ids": ids, "bought_extra": wanted, "add": wanted,
		"restock": list(object(map[string]any{"id": map[string]any{"type": "integer"}, "quantity": text()}, "id", "quantity")),
		"stock": list(object(map[string]any{
			"id": map[string]any{"type": "integer"}, "level": choice("have", "low", "out"), "quantity": text(),
		}, "id", "level", "quantity")),
	}, "bought_ids", "restock", "bought_extra", "add", "stock")
}

// kitchen describes what is at home, for prompts.
func (s *Assistant) kitchen(ctx context.Context) (string, error) {
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return "", err
	}
	levels := map[string][]string{}
	for _, p := range products {
		name := p.Name
		if p.Quantity != nil && *p.Quantity > 0 {
			name += " (" + domain.FormatAmount(*p.Quantity, p.DefaultUnit) + ")"
		}
		levels[p.StockStatus] = append(levels[p.StockStatus], name)
	}
	var b strings.Builder
	for _, level := range []struct{ status, label string }{
		{domain.StockHave, "In the kitchen"}, {domain.StockLow, "Running low"}, {domain.StockOut, "Out of stock"},
	} {
		if names := levels[level.status]; len(names) > 0 {
			fmt.Fprintf(&b, "%s: %s.\n", level.label, strings.Join(names, ", "))
		}
	}
	return b.String(), nil
}
