package service

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// shoppingPlan is what somebody has reported about goods.
type shoppingPlan struct {
	checked []int64          // items of the list that were bought
	restock map[int64]string // products that were bought, and how much, as somebody has said it
	extra   []wantedGoods    // what was bought and is in neither
	add     []wantedGoods    // what they need
	out     []int64          // products that have run out
}

type wantedGoods struct {
	name, quantity, category string
	product                  *int64 // when somebody knows it already
}

// shop does what somebody has reported. The list has only what is still needed.
func (s *Fridge) shop(ctx context.Context, plan shoppingPlan, list []domain.ShoppingItem, products []domain.Product) (domain.ShoppingUpdate, error) {
	done := domain.ShoppingUpdate{Counted: map[int64]float64{}}
	var err error
	// People, and models, say the same in several ways. It counts once.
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
		if !slices.Contains(plan.checked, item.ID) {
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
	restock := maps.Clone(plan.restock)
	var unknown []domain.ProductDraft
	for _, extra := range plan.extra {
		draft := domain.ProductDraft{Name: extra.name, Category: extra.category, StockStatus: domain.StockHave}
		if amount, unit, ok := domain.ParseAmount(extra.quantity); ok && (unit == "g" || unit == "ml") {
			draft.DefaultUnit, draft.Quantity = unit, &amount
		}
		draft = plausible(draft)
		if p := findProduct(products, draft.Name); p != nil {
			restock[p.ID] = cmp.Or(restock[p.ID], extra.quantity)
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
		if slices.Contains(plan.out, p.ID) && !bought[nameKey(p.Name)] { // "we were out of milk, so I got some"
			if err := s.SetStock(ctx, p.ID, domain.StockOut, nil); err != nil {
				return done, err
			}
			p.Report(domain.StockOut, nil)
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
	for _, item := range plan.add {
		name := plausible(domain.ProductDraft{Name: item.name, Category: item.category})
		if p := findProduct(products, name.Name); name.Name == "" || bought[nameKey(name.Name)] || p != nil && bought[nameKey(p.Name)] {
			continue // it is at home now
		}
		if err := s.AddToList(ctx, domain.ShoppingItem{Name: name.Name, Quantity: item.quantity, StoreCategory: name.Category, ProductID: item.product}); err != nil {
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
