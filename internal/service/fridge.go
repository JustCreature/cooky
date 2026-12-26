package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicFridge is published when products or the shopping list change.
const TopicFridge = "fridge"

// Fridge manages the products in the kitchen and the shopping list that refills them.
type Fridge struct {
	products *repo.Products
	shopping *repo.Shopping
	uploads  *Uploads
	matcher  *Matcher
	hub      *events.Hub

	adding sync.Mutex // two people may put the same new thing into the fridge at the same time
}

// matchTime is how long someone who ticks something off may have to wait for Gemini.
const matchTime = 6 * time.Second

// NewFridge returns a Fridge service.
func NewFridge(products *repo.Products, shopping *repo.Shopping, uploads *Uploads, matcher *Matcher, hub *events.Hub) *Fridge {
	return &Fridge{products: products, shopping: shopping, uploads: uploads, matcher: matcher, hub: hub}
}

// Products returns all products by name.
func (s *Fridge) Products(ctx context.Context) ([]domain.Product, error) { return s.products.List(ctx) }

// Product returns one product.
func (s *Fridge) Product(ctx context.Context, id int64) (domain.Product, error) {
	return s.products.Get(ctx, id)
}

// AddProduct stores a new product. When there is already one with this name, that one is restocked, and there is no second entry.
// A barcode that belongs to a product with another name is a conflict: it was typed, so it is more likely a wrong digit.
func (s *Fridge) AddProduct(ctx context.Context, d domain.ProductDraft, o domain.Origin) (domain.Product, error) {
	s.adding.Lock()
	defer s.adding.Unlock()
	products, err := s.products.List(ctx)
	if err != nil {
		return domain.Product{}, err
	}
	if known := findSame(products, d); known != nil {
		if d, err = s.checked(ctx, d, known.ID); err != nil {
			return domain.Product{}, err
		}
		return s.restock(ctx, *known, d, rated(d, o))
	}
	d, err = s.checked(ctx, d, 0)
	if err != nil {
		return domain.Product{}, err
	}
	id, err := s.products.Create(ctx, d, rated(d, o))
	if err != nil {
		return domain.Product{}, err
	}
	s.hub.Publish(TopicFridge)
	return s.products.Get(ctx, id)
}

// rated completes the origin of a product. How far Open Food Facts can be trusted follows from the values themselves.
func rated(d domain.ProductDraft, o domain.Origin) domain.Origin {
	if o.Source == domain.SourceFacts {
		return domain.FactsOrigin(d)
	}
	return o.Settled()
}

// restock updates a product that was bought or entered again, and learns the name on the package.
func (s *Fridge) restock(ctx context.Context, product domain.Product, d domain.ProductDraft, o domain.Origin) (domain.Product, error) {
	better, origin := refreshed(product, d, o)
	err := s.UpdateProduct(ctx, product.ID, better, origin)
	if errors.Is(err, domain.ErrInvalid) || errors.Is(err, domain.ErrConflict) { // the stock is right in any case
		err = s.SetStock(ctx, product.ID, better.StockStatus)
	}
	if err == nil && !sameName(product.Name, d.Name) {
		err = s.products.LearnName(ctx, product.ID, d.Name)
	}
	if err != nil {
		return product, err
	}
	if d.Image != product.Image && product.Image != "" { // the new picture is not needed
		s.uploads.Remove(ctx, d.Image)
	}
	return s.products.Get(ctx, product.ID)
}

// refreshed is a product with what is newly known about it. The name stays, because recipes use it.
func refreshed(product domain.Product, d domain.ProductDraft, o domain.Origin) (domain.ProductDraft, domain.Origin) {
	draft, origin := product.ProductDraft, product.Origin
	draft.StockStatus = d.StockStatus
	if draft.Barcode == "" {
		draft.Barcode = d.Barcode
	}
	if draft.Image == "" {
		draft.Image = d.Image
	}
	if better(d, o, product) {
		draft.Kcal, draft.Protein, draft.Fat, draft.Carbs = d.Kcal, d.Protein, d.Fat, d.Carbs
		draft.DefaultUnit, draft.GramsPerPiece = d.DefaultUnit, d.GramsPerPiece
		origin = o
	}
	return draft, origin
}

// better reports whether new nutrition values should replace the ones of a product. What a person has typed is only
// replaced by a person.
func better(d domain.ProductDraft, o domain.Origin, than domain.Product) bool {
	switch {
	case o.Source == domain.SourceManual:
		return d.Kcal+d.Protein+d.Fat+d.Carbs > 0 // otherwise only the name was typed
	case o.Source == domain.SourceShopping || than.Source == domain.SourceManual:
		return false
	case !than.HasNutrition() || than.Confidence == nil:
		return true
	}
	return o.Confidence != nil && *o.Confidence > *than.Confidence
}

// UpdateProduct replaces the details of a product, and learns other names of it.
func (s *Fridge) UpdateProduct(ctx context.Context, id int64, d domain.ProductDraft, o domain.Origin, otherNames ...string) error {
	d, err := s.checked(ctx, d, id)
	if err != nil {
		return err
	}
	before, err := s.products.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.changed(s.products.Update(ctx, id, d, rated(d, o))); err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)                            // the dish on the stove may contain it
	for _, name := range append(otherNames, before.Name) { // people may still use the old one
		if nameKey(name) != "" && !sameName(name, d.Name) {
			if err := s.products.LearnName(ctx, id, name); err != nil {
				return err
			}
		}
	}
	if before.Image != d.Image {
		s.uploads.Remove(ctx, before.Image)
	}
	return nil
}

// checked cleans up a draft and makes sure that it makes sense. The id is 0 for a new product.
func (s *Fridge) checked(ctx context.Context, d domain.ProductDraft, id int64) (domain.ProductDraft, error) {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		return d, fmt.Errorf("%w: a product needs a name", domain.ErrInvalid)
	}
	if d.DefaultUnit == "pcs" && d.GramsPerPiece == nil {
		return d, fmt.Errorf("%w: enter how much one piece weighs", domain.ErrInvalid)
	}
	if d.Protein+d.Fat+d.Carbs > 101 { // labels are rounded
		return d, fmt.Errorf("%w: 100 g cannot contain more than 100 g of protein, fat and carbs", domain.ErrInvalid)
	}
	if d.Barcode != "" {
		other, err := s.products.ByBarcode(ctx, d.Barcode)
		switch {
		case err == nil && other.ID != id:
			return d, fmt.Errorf("%w: %s already has this barcode", domain.ErrConflict, other.Name)
		case err != nil && !errors.Is(err, domain.ErrNotFound):
			return d, err
		}
	}
	return d, nil
}

// SetStock changes how much of a product is left.
func (s *Fridge) SetStock(ctx context.Context, id int64, status string) error {
	return s.changed(s.products.SetStock(ctx, id, status))
}

// DeleteProduct removes a product.
func (s *Fridge) DeleteProduct(ctx context.Context, id int64) error {
	product, err := s.products.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.changed(s.products.Delete(ctx, id)); err != nil {
		return err
	}
	s.uploads.Remove(ctx, product.Image)
	return nil
}

// ShoppingList returns all items, open ones first.
func (s *Fridge) ShoppingList(ctx context.Context) ([]domain.ShoppingItem, error) {
	return s.shopping.List(ctx)
}

// AddToList puts something on the shopping list. Something that is already waiting there is not added twice,
// unless it is there for a recipe: that disappears when the recipe is taken off the plan.
func (s *Fridge) AddToList(ctx context.Context, item domain.ShoppingItem) error {
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" {
		return fmt.Errorf("%w: what do you need?", domain.ErrInvalid)
	}
	items, err := s.shopping.List(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(items, func(i domain.ShoppingItem) bool {
		return !i.IsBought && i.RecipeID == nil && sameName(i.Name, item.Name) && i.Quantity == item.Quantity
	}) {
		return nil
	}
	products, err := s.products.List(ctx)
	if err != nil {
		return err
	}
	if p := findProduct(products, item.Name); p != nil {
		item.ProductID, item.StoreCategory = &p.ID, p.Category
	}
	_, err = s.shopping.Add(ctx, item)
	return s.changed(err)
}

// Buy checks items off the list and puts them in the fridge. Things the fridge does not know yet become new products.
func (s *Fridge) Buy(ctx context.Context, ids ...int64) error {
	items, err := s.shopping.List(ctx)
	if err != nil {
		return err
	}
	bought := make([]domain.ShoppingItem, 0, len(ids))
	for _, id := range ids {
		at := slices.IndexFunc(items, func(i domain.ShoppingItem) bool { return i.ID == id })
		if at < 0 {
			return fmt.Errorf("%w: shopping item %d", domain.ErrNotFound, id)
		}
		bought = append(bought, items[at])
	}
	if err := s.recognise(ctx, bought); err != nil {
		return err
	}

	s.adding.Lock()
	defer s.adding.Unlock()
	products, err := s.products.List(ctx)
	if err != nil {
		return err
	}
	purchases := make([]domain.Purchase, 0, len(ids))
	created := map[string]int{}   // purchases of new products by name, so that two recipes needing eggs create them once
	linked := map[string]*int64{} // products of the items that know theirs, for the others with the same name
	for _, item := range bought {
		if item.ProductID != nil {
			linked[nameKey(item.Name)] = item.ProductID
		}
	}
	for _, item := range bought {
		if item.ProductID == nil {
			item.ProductID = linked[nameKey(item.Name)]
		}
		if p := findProduct(products, item.Name); item.ProductID == nil && p != nil {
			item.ProductID = &p.ID
		}
		if item.ProductID == nil {
			if first, ok := created[nameKey(item.Name)]; ok {
				purchases[first].ItemIDs = append(purchases[first].ItemIDs, item.ID)
				continue
			}
			created[nameKey(item.Name)] = len(purchases)
		}
		purchases = append(purchases, domain.Purchase{ItemIDs: []int64{item.ID}, ProductID: item.ProductID, Product: domain.ProductDraft{
			Name: item.Name, Category: item.StoreCategory, StockStatus: domain.StockHave, DefaultUnit: "g",
		}})
	}
	return s.changed(s.shopping.Buy(ctx, purchases))
}

// recognise asks Gemini which products the items are that have a name we have not seen before. "Eggs" may well be the
// "Bio-Eier (Alnatura)" in the fridge. Without an answer they become new products.
func (s *Fridge) recognise(ctx context.Context, items []domain.ShoppingItem) error {
	products, err := s.products.List(ctx)
	if err != nil {
		return err
	}
	var unknown []purchase
	var at []int
	for i, item := range items {
		if item.ProductID == nil && findProduct(products, item.Name) == nil {
			unknown, at = append(unknown, purchase{name: item.Name}), append(at, i)
		}
	}
	quick, cancel := context.WithTimeout(ctx, matchTime)
	defer cancel()
	matches, err := s.matcher.match(quick, unknown, products, nil)
	if err != nil {
		slog.WarnContext(ctx, "bought items were not compared with the fridge", "err", err)
		return ctx.Err()
	}
	for i, m := range matches {
		if m.product != nil {
			items[at[i]].ProductID = &m.product.ID
		}
	}
	return nil
}

// buyAs checks items off the list because this product was bought, and returns their names.
func (s *Fridge) buyAs(ctx context.Context, productID int64, ids ...int64) ([]string, error) {
	items, err := s.shopping.List(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	purchase := domain.Purchase{ProductID: &productID}
	for _, i := range items {
		if !i.IsBought && slices.Contains(ids, i.ID) {
			names, purchase.ItemIDs = append(names, i.Name), append(purchase.ItemIDs, i.ID)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	return names, s.changed(s.shopping.Buy(ctx, []domain.Purchase{purchase}))
}

// PutBack undoes a check mark. The product keeps its stock level, because nobody knows what it was before.
func (s *Fridge) PutBack(ctx context.Context, ids ...int64) error {
	return s.changed(s.shopping.PutBack(ctx, ids...))
}

// RemoveFromList deletes an item from the shopping list.
func (s *Fridge) RemoveFromList(ctx context.Context, id int64) error {
	return s.changed(s.shopping.Delete(ctx, id))
}

// ClearBought deletes everything that is checked off.
func (s *Fridge) ClearBought(ctx context.Context) error {
	return s.changed(s.shopping.DeleteBought(ctx))
}

func (s *Fridge) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicFridge)
	}
	return err
}

func nameKey(name string) string { return domain.NameKey(name) }

func sameName(a, b string) bool { return nameKey(a) == nameKey(b) }

// findSame finds the product that a draft is about by its name. Another barcode is another product, whatever its name is.
func findSame(products []domain.Product, d domain.ProductDraft) *domain.Product {
	return findProduct(slices.DeleteFunc(slices.Clone(products), func(p domain.Product) bool {
		return p.Barcode != "" && d.Barcode != "" && p.Barcode != d.Barcode
	}), d.Name)
}

// findProduct finds a product by its name, or by another name that was used for it before.
func findProduct(products []domain.Product, name string) *domain.Product {
	for i := range products {
		if sameName(products[i].Name, name) {
			return &products[i]
		}
	}
	for i := range products {
		if slices.Contains(products[i].OtherNames, nameKey(name)) {
			return &products[i]
		}
	}
	return nil
}
