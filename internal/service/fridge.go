package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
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
	now      func() time.Time

	adding   sync.Mutex // two people may put the same new thing into the fridge at the same time
	pictures sync.Mutex // or send the same photo
}

// samePurchase is how long after a check mark a photo or a scan of the product still belongs to the same purchase.
const samePurchase = 30 * time.Minute

// matchTime is how long someone who ticks something off may have to wait for Gemini.
const matchTime = 6 * time.Second

// NewFridge returns a Fridge service.
func NewFridge(products *repo.Products, shopping *repo.Shopping, uploads *Uploads, matcher *Matcher, hub *events.Hub, now func() time.Time) *Fridge {
	return &Fridge{products: products, shopping: shopping, uploads: uploads, matcher: matcher, hub: hub, now: now}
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
		if d, err = s.checked(ctx, d, known); err != nil {
			return domain.Product{}, err
		}
		return s.restock(ctx, *known, d, rated(d, o), 1)
	}
	d, err = s.checked(ctx, d, nil)
	if err != nil {
		return domain.Product{}, err
	}
	d.Settle(nil)
	id, err := s.products.Create(ctx, d, rated(d, o))
	if err != nil {
		return domain.Product{}, err
	}
	s.keepPhotos(ctx, id, domain.PhotoOfFront, d.Image)
	s.hub.Publish(TopicFridge)
	s.completeDishes(ctx, id, true)
	return s.products.Get(ctx, id)
}

// completeDishes tells the dishes of today, or of last night, what the fridge has just learned about a product. Counted means that somebody has said how
// much there is now, so nothing leaves the fridge. It is no reason to fail: the product is stored, and people can still correct the dish.
func (s *Fridge) completeDishes(ctx context.Context, id int64, counted bool) {
	some, err := s.products.CompleteDishes(ctx, id, s.now().Add(-24*time.Hour), counted)
	if err != nil {
		slog.WarnContext(ctx, "the dishes of today do not know a product", "product", id, "err", err)
	}
	if some {
		s.hub.Publish(TopicMacros)
		s.hub.Publish(TopicFridge)
	}
}

// rated completes the origin of a product. How far Open Food Facts can be trusted follows from the values themselves.
func rated(d domain.ProductDraft, o domain.Origin) domain.Origin {
	if o.Source == domain.SourceFacts {
		return domain.FactsOrigin(d)
	}
	return o.Settled()
}

// restock updates a product of which so many packages were bought, or that was entered again, and learns the name on the package.
func (s *Fridge) restock(ctx context.Context, product domain.Product, d domain.ProductDraft, o domain.Origin, packages float64) (domain.Product, error) {
	better, origin := refreshed(product, d, o, packages)
	err := s.UpdateProduct(ctx, product.ID, better, origin, d.Name)
	if errors.Is(err, domain.ErrInvalid) || errors.Is(err, domain.ErrConflict) { // the stock is right in any case
		stock := domain.ProductDraft{StockStatus: d.StockStatus, Quantity: d.Quantity, Package: d.Package, Pieces: d.Pieces, DefaultUnit: d.DefaultUnit, GramsPerPiece: d.GramsPerPiece}
		better, origin = refreshed(product, stock, domain.Origin{Source: domain.SourceShopping}, packages)
		err = s.UpdateProduct(ctx, product.ID, better, origin, d.Name)
	}
	if err != nil {
		return product, err
	}
	if d.Image != product.Image {
		s.keepPhotos(ctx, product.ID, domain.PhotoOfFront, d.Image)
	}
	return s.products.Get(ctx, product.ID)
}

// beforePurchase returns a product without what check marks have just added, because a photo or a scan knows better how much
// it was. It changes nothing: after the better number is stored, replacedChecks has to follow.
func (s *Fridge) beforePurchase(ctx context.Context, id int64) (domain.Product, error) {
	counted, err := s.shopping.Counted(ctx, id, s.now().Add(-samePurchase))
	if err != nil {
		return domain.Product{}, err
	}
	product, err := s.products.Get(ctx, id)
	product.Forget(counted)
	return product, err
}

// replacedChecks makes sure that nobody subtracts again what the last purchase has replaced.
func (s *Fridge) replacedChecks(ctx context.Context, id int64) error {
	return s.shopping.ForgetCounted(ctx, id, s.now().Add(-samePurchase))
}

// Remember makes sure that the fridge knows a product that somebody ate from its package, so that people find it and can buy it again.
// A new one has the packages that these grams came from, and is out when nobody knows what a package holds. One that is there keeps its stock
// and its name, and learns the rest. Known is nil when only the name may match.
func (s *Fridge) Remember(ctx context.Context, known *domain.Product, seen domain.ScanResult, grams float64, check func(domain.ProductDraft) error) (domain.Product, error) {
	s.adding.Lock()
	defer s.adding.Unlock()
	d := seen.Draft
	if known == nil {
		products, err := s.products.List(ctx)
		if err != nil {
			return domain.Product{}, err
		}
		if known = findSame(products, d); known == nil && d.Barcode != "" { // somebody else may have been faster
			if at := slices.IndexFunc(products, func(p domain.Product) bool { return p.Barcode == d.Barcode }); at >= 0 {
				known = &products[at]
			}
		}
	}
	if known != nil {
		draft, origin := informed(*known, d, seen.Origin)
		// Ticked off on the shopping list, when nobody knew what a package holds. Now it is known, and this is the first one opened.
		bought := !known.HasNutrition() && known.Package == nil && known.Quantity == nil && known.StockStatus == domain.StockHave
		if opened := draft.Opened(grams); bought && opened > 0 {
			draft.Measure(opened)
		}
		if err := check(draft); err != nil {
			return *known, err
		}
		if err := s.UpdateProduct(ctx, known.ID, draft, origin, seen.PackageName); err != nil {
			return *known, err
		}
		if d.Image != known.Image {
			s.keepPhotos(ctx, known.ID, domain.PhotoOfFront, d.Image)
		}
		return s.products.Get(ctx, known.ID)
	}
	d.StockStatus = domain.StockOut
	d.Measure(d.Opened(grams))
	d, err := s.checked(ctx, d, nil)
	if err == nil {
		err = check(d)
	}
	if err != nil {
		return domain.Product{}, err
	}
	id, err := s.products.Create(ctx, d, rated(d, seen.Origin))
	if err == nil && seen.PackageName != "" && !sameName(seen.PackageName, d.Name) {
		err = s.products.LearnName(ctx, id, seen.PackageName)
	}
	if err != nil {
		return domain.Product{}, err
	}
	s.keepPhotos(ctx, id, domain.PhotoOfFront, d.Image)
	s.hub.Publish(TopicFridge)
	return s.products.Get(ctx, id)
}

// informed is a product with what is newly known about it. Its stock stays, and so does its name, because recipes use it.
func informed(product domain.Product, d domain.ProductDraft, o domain.Origin) (domain.ProductDraft, domain.Origin) {
	draft, origin := product.ProductDraft, product.Origin
	if draft.Barcode == "" {
		draft.Barcode = d.Barcode
	}
	if draft.Image == "" {
		draft.Image = d.Image
	}
	draft.LearnFiber(d)
	if better(d, o, product) {
		draft.Kcal, draft.Protein, draft.Fat, draft.Carbs = d.Kcal, d.Protein, d.Fat, d.Carbs
		if draft.DefaultUnit = d.DefaultUnit; draft.GramsPerPiece == nil {
			draft.GramsPerPiece = d.GramsPerPiece
		}
		draft.Quantity, draft.Package = inUnitOf(draft, product.ProductDraft, draft.Quantity), inUnitOf(draft, product.ProductDraft, draft.Package)
		origin = o
	}
	draft.LearnPackage(d, o.Source == domain.SourceManual)
	draft.InPackages = draft.Package != nil && (draft.InPackages || d.InPackages) // a scan or a receipt does not know how people count it
	return draft, origin
}

// refreshed is a product with what is newly known about it, and with the bought quantity of the draft, or so many packages.
func refreshed(product domain.Product, d domain.ProductDraft, o domain.Origin, packages float64) (domain.ProductDraft, domain.Origin) {
	draft, origin := informed(product, d, o)
	if d.StockStatus != domain.StockHave { // not a purchase: somebody says what is left
		draft.Report(d.StockStatus, inUnitOf(draft, d, d.Quantity))
		return draft, origin
	}
	bought := inUnitOf(draft, d, d.Quantity)
	if bought == nil && draft.Package != nil {
		bought = new(*draft.Package * packages)
	}
	draft.Bought(bought)
	return draft, origin
}

// inUnitOf converts an amount from one draft to the unit of another. It is nil when that is not possible.
func inUnitOf(to, from domain.ProductDraft, amount *float64) *float64 {
	if amount == nil || *amount == 0 || to.DefaultUnit == from.DefaultUnit {
		return amount
	}
	grams, ok := from.Grams(*amount, from.DefaultUnit)
	if !ok {
		return nil
	}
	if converted, ok := to.InUnit(grams, "g"); ok && converted > 0 {
		return &converted
	}
	return nil
}

// better reports whether new nutrition values should replace the ones of a product. What a person has typed is only
// replaced by a person, and a label that somebody has read again goes before the older one when it says something else.
func better(d domain.ProductDraft, o domain.Origin, than domain.Product) bool {
	switch {
	case o.Source == domain.SourceManual:
		return d.Kcal+d.Protein+d.Fat+d.Carbs > 0 // otherwise only the name was typed
	case o.Source == domain.SourceShopping || than.Source == domain.SourceManual:
		return false
	case !than.HasNutrition() || than.Confidence == nil:
		return true
	case o.Confidence == nil:
		return false
	case o.Rank() != than.Rank():
		return o.Rank() > than.Rank()
	case o.Source == domain.SourceLabel && o.Clear(): // the same table once more is only news when the database agrees with it now
		return !d.Agrees(than.ProductDraft) || o.Confirmed()
	}
	return *o.Confidence > *than.Confidence
}

// UpdateProduct replaces the details of a product, and learns another name of it unless that is empty.
func (s *Fridge) UpdateProduct(ctx context.Context, id int64, d domain.ProductDraft, o domain.Origin, otherName string) error {
	before, err := s.products.Get(ctx, id)
	if err != nil {
		return err
	}
	if d, err = s.checked(ctx, d, &before); err != nil {
		return err
	}
	d.Settle(before.Quantity)
	if d.Fiber == nil { // somebody has left it out, and that is no reason to forget it
		d.Fiber, d.FiberSource = before.Fiber, before.FiberSource
	}
	origin := rated(d, o)
	if o.Source == before.Source && d.SameValues(before.ProductDraft) && o.Source == domain.SourceFacts { // another name says nothing about the values
		origin = before.Origin
	}
	if err := s.changed(s.products.Update(ctx, id, d, origin)); err != nil {
		return err
	}
	s.hub.Publish(TopicCooking)                             // the dish on the stove may contain it
	for _, name := range []string{otherName, before.Name} { // people may still use the old one, and the dishes of today have it
		if nameKey(name) != "" && !sameName(name, d.Name) {
			if err := s.products.LearnName(ctx, id, name); err != nil {
				return err
			}
		}
	}
	s.completeDishes(ctx, id, d.Quantity != nil && (before.Quantity == nil || *d.Quantity != *before.Quantity))
	if d.Image != "" && d.Image != before.Image { // the old one stays among the photos
		if name, err := s.keepPhoto(ctx, id, domain.PhotoOfFront, d.Image); err != nil {
			return err
		} else if err := s.changed(s.products.SetMainPhoto(ctx, id, name)); err != nil {
			return err
		}
	}
	return nil
}

// ChangeProduct corrects some details of a product. Everything else stays as it was.
func (s *Fridge) ChangeProduct(ctx context.Context, id int64, c domain.ProductChange) (domain.Product, error) {
	product, err := s.products.Get(ctx, id)
	if err != nil {
		return product, err
	}
	draft, origin, err := product.Changed(c)
	if err != nil {
		return product, err
	}
	if err := s.UpdateProduct(ctx, id, draft, origin, ""); err != nil {
		return product, err
	}
	return s.products.Get(ctx, id)
}

// SaveScan updates a product with what a scan has suggested and somebody has confirmed, and learns the name on the package.
func (s *Fridge) SaveScan(ctx context.Context, id int64, d domain.ProductDraft, o domain.Origin, packageName string) error {
	if err := s.UpdateProduct(ctx, id, d, o, packageName); err != nil {
		return err
	}
	return s.replacedChecks(ctx, id)
}

// checked cleans up a draft and makes sure that it makes sense. Before is nil for a new product.
func (s *Fridge) checked(ctx context.Context, d domain.ProductDraft, before *domain.Product) (domain.ProductDraft, error) {
	d.Name = strings.TrimSpace(d.Name)
	d.SettleFiber()
	if before == nil {
		d.SettlePackage(nil)
	} else {
		d.StopCounting(before.ProductDraft)
		d.SettlePackage(&before.ProductDraft)
	}
	d.InPackages = d.InPackages && d.Package != nil
	if d.Name == "" {
		return d, fmt.Errorf("%w: a product needs a name", domain.ErrInvalid)
	}
	if d.DefaultUnit == "pcs" && d.GramsPerPiece == nil {
		return d, fmt.Errorf("%w: enter how much one piece weighs", domain.ErrInvalid)
	}
	if d.Overfull() {
		return d, fmt.Errorf("%w: 100 g cannot contain more than 100 g of protein, fat, carbs and fiber. The carbs are without the fiber", domain.ErrInvalid)
	}
	if d.TinyPackage() && (before == nil || before.Package == nil || *before.Package != *d.Package) { // an old mistake is no reason to refuse other changes
		return d, fmt.Errorf("%w: a package of %s is too small, check the number and its unit", domain.ErrInvalid, domain.FormatAmount(*d.Package, d.DefaultUnit))
	}
	if d.Image != "" && (before == nil || before.Image != d.Image) && !s.uploads.has(d.Image) {
		return d, fmt.Errorf("%w: the picture is not there any more, please take it again", domain.ErrInvalid)
	}
	if d.Barcode != "" {
		other, err := s.products.ByBarcode(ctx, d.Barcode)
		switch {
		case err == nil && (before == nil || other.ID != before.ID):
			return d, fmt.Errorf("%w: %s already has this barcode", domain.ErrConflict, other.Name)
		case err != nil && !errors.Is(err, domain.ErrNotFound):
			return d, err
		}
	}
	return d, nil
}

// SetStock changes how much of a product is left: its level, its quantity in the default unit, or both. An empty level and
// a quantity of nil stay as they are.
func (s *Fridge) SetStock(ctx context.Context, id int64, level string, quantity *float64) error {
	if level == "" && quantity == nil {
		return fmt.Errorf("%w: enter have, low or out, or a quantity", domain.ErrInvalid)
	}
	return s.changed(s.products.ChangeStock(ctx, id, func(d *domain.ProductDraft) { d.Report(level, quantity) }))
}

// Restock adds what somebody says they have bought, such as "2 l", or one package when they do not say how much. It returns how much more there is now.
func (s *Fridge) Restock(ctx context.Context, id int64, bought string) (added float64, err error) {
	err = s.changed(s.products.ChangeStock(ctx, id, func(d *domain.ProductDraft) {
		before := d.Left()
		amount := d.Package
		if said, ok := d.Amount(bought); ok && said > 0 {
			amount = &said
		}
		d.Bought(amount)
		added = max(0, d.Left()-before)
	}))
	return added, err
}

// DeleteProduct removes a product.
func (s *Fridge) DeleteProduct(ctx context.Context, id int64) error {
	photos, err := s.products.Photos(ctx, id)
	if err != nil {
		return err
	}
	if err := s.changed(s.products.Delete(ctx, id)); err != nil {
		return err
	}
	for _, p := range photos {
		s.uploads.Remove(ctx, p.Name)
	}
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
	if p := ingredientProduct(products, domain.Ingredient{Name: item.Name, ProductID: item.ProductID}); p != nil {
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
	groups := map[string]int{} // purchases by product, or by name for new ones, so that two recipes needing eggs buy them once
	needs := [][]domain.ShoppingItem{}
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
		key := nameKey(item.Name)
		if item.ProductID != nil {
			key = fmt.Sprintf("#%d", *item.ProductID)
		}
		if at, ok := groups[key]; ok {
			purchases[at].ItemIDs, needs[at] = append(purchases[at].ItemIDs, item.ID), append(needs[at], item)
			continue
		}
		groups[key] = len(purchases)
		purchases, needs = append(purchases, domain.Purchase{ItemIDs: []int64{item.ID}, ProductID: item.ProductID, Product: domain.ProductDraft{
			Name: item.Name, Category: item.StoreCategory, StockStatus: domain.StockHave, DefaultUnit: "g",
		}}), append(needs, []domain.ShoppingItem{item})
	}
	for i := range purchases {
		p := &purchases[i]
		if p.ProductID == nil {
			if _, unit, ok := domain.ParseAmount(needs[i][0].Quantity); ok && unit == "ml" {
				p.Product.DefaultUnit = unit
			}
			p.Product.Quantity = purchased(p.Product, needs[i])
		} else if at := slices.IndexFunc(products, func(known domain.Product) bool { return known.ID == *p.ProductID }); at >= 0 {
			p.Amount = purchased(products[at].ProductDraft, needs[i])
		}
	}
	return s.changed(s.shopping.Buy(ctx, purchases, s.now()))
}

// purchased returns how much of a product was bought when these items are checked off, or nil when nobody knows. People write
// down what they buy, such as "2 l". A recipe only says what it needs, and that is bought in whole packages.
func purchased(d domain.ProductDraft, items []domain.ShoppingItem) *float64 {
	sum, exact := 0.0, true
	for _, item := range items {
		amount, ok := d.Amount(item.Quantity)
		sum += amount
		exact = exact && ok && item.RecipeID == nil
	}
	if exact && sum > 0 {
		return &sum
	}
	if d.Package == nil {
		return nil
	}
	packages := max(1, math.Ceil(sum / *d.Package)) * *d.Package
	return &packages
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
	purchase := domain.Purchase{ProductID: &productID, Counted: true}
	for _, i := range items {
		if !i.IsBought && slices.Contains(ids, i.ID) {
			names, purchase.ItemIDs = append(names, i.Name), append(purchase.ItemIDs, i.ID)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	return names, s.changed(s.shopping.Buy(ctx, []domain.Purchase{purchase}, s.now()))
}

// PutBack undoes check marks, and takes back what they have added. A product without a quantity keeps its level, because
// nobody knows what it was before.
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
