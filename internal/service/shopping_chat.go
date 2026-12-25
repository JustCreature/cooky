package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

const shoppingRules = `Update a household's shopping list and fridge from a chat message. You get both as JSON.
- "bought_ids": ids from "list" that the message says were bought. "Bought everything except lemon" means every id except the lemons.
  Match by meaning and across languages: "Eier" are "Eggs". Only use ids that are in the list.
- "add": things to buy that the message asks for and that are not in the list yet. Also something that ran out.
  Something that was bought without being on the list goes to "restock" if the fridge has it, and otherwise to "bought_extra".
- "stock": fridge products whose level the message changes, for example "we are out of milk" (out) or "little rice left" (low).
- "restock": ids of fridge products that were bought although they are not in the list.
Never guess: leave a field empty when the message says nothing about it. Keep the names short and in the language of the message.`

// UpdateShopping applies a report such as "bought everything except lemon" to the shopping list and the fridge.
func (s *Assistant) UpdateShopping(ctx context.Context, message string) (domain.ShoppingUpdate, error) {
	var done domain.ShoppingUpdate
	list, err := s.fridge.ShoppingList(ctx)
	if err != nil {
		return done, err
	}
	list = slices.DeleteFunc(list, func(i domain.ShoppingItem) bool { return i.IsBought })
	products, err := s.fridge.Products(ctx)
	if err != nil {
		return done, err
	}
	question, err := shoppingQuestion(message, list, products)
	if err != nil {
		return done, err
	}
	type wanted struct {
		Name     string `json:"name"`
		Quantity string `json:"quantity"`
		Category string `json:"category"`
	}
	var plan struct {
		Bought  []int64  `json:"bought_ids"`
		Restock []int64  `json:"restock"`
		Extra   []wanted `json:"bought_extra"`
		Add     []wanted `json:"add"`
		Stock   []struct {
			ID    int64  `json:"id"`
			Level string `json:"level"`
		} `json:"stock"`
	}
	if err := s.quick.JSON(ctx, shoppingRules, question, shoppingSchema(), &plan); err != nil {
		return done, err
	}

	// Gemini only suggests. Ids that do not exist are dropped instead of failing the whole message.
	var ids []int64
	for _, item := range list {
		if slices.Contains(plan.Bought, item.ID) {
			ids = append(ids, item.ID)
			done.Bought = append(done.Bought, item.Name)
		} else {
			done.Left = append(done.Left, item.Name)
		}
	}
	if len(ids) > 0 {
		if err := s.fridge.Buy(ctx, ids...); err != nil {
			return done, err
		}
	}
	for _, p := range products {
		level := ""
		if slices.Contains(plan.Restock, p.ID) {
			level = domain.StockHave
			done.Bought = append(done.Bought, p.Name)
		}
		for _, change := range plan.Stock {
			if change.ID == p.ID && (change.Level == domain.StockLow || change.Level == domain.StockOut) {
				level = change.Level
				done.Stock = append(done.Stock, p.Name+": "+level)
			}
		}
		if level == "" {
			continue
		}
		if err := s.fridge.SetStock(ctx, p.ID, level); err != nil {
			return done, err
		}
	}
	for _, extra := range plan.Extra {
		draft := plausible(domain.ProductDraft{Name: extra.Name, Category: extra.Category, StockStatus: domain.StockHave})
		if draft.Name == "" || findProduct(products, draft.Name) != nil {
			continue
		}
		if _, err := s.fridge.AddProduct(ctx, draft, domain.SourceShopping); err != nil {
			return done, err
		}
		done.Bought = append(done.Bought, draft.Name)
	}
	for _, item := range plan.Add {
		name := plausible(domain.ProductDraft{Name: item.Name, Category: item.Category})
		if name.Name == "" {
			continue
		}
		if err := s.fridge.AddToList(ctx, domain.ShoppingItem{Name: name.Name, Quantity: item.Quantity, StoreCategory: name.Category}); err != nil {
			return done, err
		}
		done.Added = append(done.Added, name.Name)
	}
	return done, nil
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
		data.Fridge = append(data.Fridge, entry{p.ID, p.Name, p.StockStatus})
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
		"bought_ids": ids, "restock": ids, "bought_extra": wanted, "add": wanted,
		"stock": list(object(map[string]any{"id": map[string]any{"type": "integer"}, "level": choice("low", "out")}, "id", "level")),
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
		levels[p.StockStatus] = append(levels[p.StockStatus], p.Name)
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
