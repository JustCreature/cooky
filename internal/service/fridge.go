package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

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
	hub      *events.Hub
}

// NewFridge returns a Fridge service.
func NewFridge(products *repo.Products, shopping *repo.Shopping, uploads *Uploads, hub *events.Hub) *Fridge {
	return &Fridge{products: products, shopping: shopping, uploads: uploads, hub: hub}
}

// Products returns all products by name.
func (s *Fridge) Products(ctx context.Context) ([]domain.Product, error) { return s.products.List(ctx) }

// Product returns one product.
func (s *Fridge) Product(ctx context.Context, id int64) (domain.Product, error) {
	return s.products.Get(ctx, id)
}

// AddProduct stores a new product.
func (s *Fridge) AddProduct(ctx context.Context, d domain.ProductDraft, o domain.Origin) (domain.Product, error) {
	d, err := s.checked(ctx, d, 0)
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

// UpdateProduct replaces the details of a product.
func (s *Fridge) UpdateProduct(ctx context.Context, id int64, d domain.ProductDraft, o domain.Origin) error {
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
	s.hub.Publish(TopicCooking) // the dish on the stove may contain it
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
	products, err := s.products.List(ctx)
	if err != nil {
		return err
	}
	purchases := make([]domain.Purchase, 0, len(ids))
	created := map[string]int{}   // purchases of new products by name, so that two recipes needing eggs create them once
	linked := map[string]*int64{} // products of the items that know theirs, for the others with the same name
	for _, i := range items {
		if i.ProductID != nil && slices.Contains(ids, i.ID) {
			linked[nameKey(i.Name)] = i.ProductID
		}
	}
	for _, id := range ids {
		at := slices.IndexFunc(items, func(i domain.ShoppingItem) bool { return i.ID == id })
		if at < 0 {
			return fmt.Errorf("%w: shopping item %d", domain.ErrNotFound, id)
		}
		item := items[at]
		if item.ProductID == nil {
			item.ProductID = linked[nameKey(item.Name)]
		}
		if item.ProductID == nil {
			if p := findProduct(products, item.Name); p != nil {
				item.ProductID = &p.ID
			}
		}
		if item.ProductID == nil {
			if first, ok := created[nameKey(item.Name)]; ok {
				purchases[first].ItemIDs = append(purchases[first].ItemIDs, id)
				continue
			}
			created[nameKey(item.Name)] = len(purchases)
		}
		purchases = append(purchases, domain.Purchase{ItemIDs: []int64{id}, ProductID: item.ProductID, Product: domain.ProductDraft{
			Name: item.Name, Category: item.StoreCategory, StockStatus: domain.StockHave, DefaultUnit: "g",
		}})
	}
	return s.changed(s.shopping.Buy(ctx, purchases))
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

func findProduct(products []domain.Product, name string) *domain.Product {
	for i := range products {
		if sameName(products[i].Name, name) {
			return &products[i]
		}
	}
	return nil
}
