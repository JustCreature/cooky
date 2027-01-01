package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// ChangeStock changes what the fridge knows about a product, or adds a new one.
func (s *Actions) ChangeStock(ctx context.Context, in domain.ChangeStock) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	p, question := s.theProduct(ctx, k, in.Product)
	switch {
	case question != nil:
		return *question, nil
	case p == nil && in.Left+in.Add == "" && !in.Delete:
		return s.changeEstimate(ctx, k, in)
	case p == nil && (in.Delete || in.Name != ""):
		return k.not("I cannot find %s in the fridge.", in.Product)
	case p == nil:
		return s.newProduct(ctx, k, in)
	case in.Delete:
		if key := fmt.Sprintf("delete product %d", p.ID); in.Confirmed != key {
			question, err := k.not("Everything that the app knows about %s would be gone. Shall I really delete it?", p.Name)
			question.Confirm = key
			return question, err
		}
		return did(k.l.say("Deleted: %s.", p.Name)), s.Fridge.DeleteProduct(ctx, p.ID)
	}
	c := domain.ProductChange{Name: strings.TrimSpace(in.Name), Category: in.Category, Kcal: in.Kcal, Protein: in.Protein, Fat: in.Fat, Carbs: in.Carbs, Fiber: in.Fiber}
	if in.Estimated {
		values := domain.FoodValues{}.Settled()
		c.Source, c.Confidence = values.Source, values.Confidence
	}
	if in.Piece != "" {
		if c.GramsPerPiece, err = pieceWeight(in.Piece); err != nil {
			return domain.Outcome{}, err
		}
	}
	if in.Package != "" {
		size := domain.ProductDraft{DefaultUnit: p.DefaultUnit, GramsPerPiece: cmp.Or(c.GramsPerPiece, p.GramsPerPiece)}
		size.ReadPackage(in.Package)
		if c.Package, c.Pieces = inUnitOf(p.ProductDraft, size, size.Package), size.Pieces; c.Package == nil && c.Pieces == nil {
			return domain.Outcome{}, fmt.Errorf("%w: package must say what one holds, such as 1 l, or 4 pcs, 400 g, and not %q", domain.ErrInvalid, in.Package)
		}
	}
	better, _, err := p.Changed(c) // what somebody says about the package counts for the amounts that they name
	if err != nil {
		return domain.Outcome{}, err
	}
	if question, err := k.count(&better, in); question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	if in.Left+in.Add != "" {
		c.StockStatus, c.Quantity = better.StockStatus, better.Quantity
	}
	changed, err := s.Fridge.ChangeProduct(ctx, p.ID, c)
	if err != nil {
		return domain.Outcome{}, err
	}
	return did(k.changes(changed, in)), nil
}

// changeEstimate is about food that is only in recipes. Its calories are estimated, unless a person knows them better.
func (s *Actions) changeEstimate(ctx context.Context, k kitchen, in domain.ChangeStock) (domain.Outcome, error) {
	all, err := s.Estimates.repo.All(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	names := make([]called, len(all))
	for i, e := range all {
		names[i] = called{name: e.Name}
	}
	found := closest(in.Product, names)
	if len(found) == 0 || in.Name != "" {
		return k.not("I cannot find %s in the fridge.", in.Product)
	}
	e := all[found[0]]
	changed := false
	for to, value := range map[*float64]*float64{&e.Kcal: in.Kcal, &e.Protein: in.Protein, &e.Fat: in.Fat, &e.Carbs: in.Carbs, &e.Fiber: in.Fiber} {
		if value != nil {
			*to, changed = *value, true
		}
	}
	if in.Piece != "" {
		grams, err := pieceWeight(in.Piece)
		if err != nil {
			return domain.Outcome{}, err
		}
		e.Piece, changed = *grams, true
	}
	if changed && !in.Estimated {
		e.Confidence = 100
	}
	if changed {
		if err := s.Estimates.Correct(ctx, e); err != nil {
			return domain.Outcome{}, err
		}
		return did(k.l.say("%s: 100 g have %s kcal, in all recipes.", e.Name, number(e.Kcal))), nil
	}
	return did(k.l.say("%s is not in the fridge, so its calories are estimated: 100 g have %s kcal.", e.Name, number(e.Kcal))), nil
}

// count changes how much there is. It asks when nobody can calculate that.
func (k kitchen) count(d *domain.ProductDraft, in domain.ChangeStock) (*domain.Outcome, error) {
	left := strings.ToLower(strings.TrimSpace(in.Left))
	if slices.Contains([]string{domain.StockHave, domain.StockLow, domain.StockOut}, left) {
		d.Report(left, nil)
	} else if left != "" {
		amount, question, err := k.stock(*d, left)
		if question != nil || err != nil {
			return question, err
		}
		d.Report("", &amount)
	}
	if in.Add == "" {
		return nil, nil
	}
	amount, question, err := k.stock(*d, in.Add)
	if question == nil && err == nil {
		d.Bought(&amount)
	}
	return question, err
}

// stock reads an amount in the unit of a product.
func (k kitchen) stock(d domain.ProductDraft, text string) (float64, *domain.Outcome, error) {
	had, ok := domain.ParseHad(text)
	switch {
	case !ok || had.Percent > 0:
		return 0, nil, fmt.Errorf("%w: the amount must be like 200 g, 3 pcs or 1 pack, and not %q", domain.ErrInvalid, text)
	case had.Nothing():
		return 0, nil, nil
	case had.Unit == "" && d.DefaultUnit == "pcs":
		had.Unit = "pcs"
	case had.Unit == "":
		had.Unit = "pack"
	}
	if amount, ok := d.InUnit(had.Amount, had.Unit); ok {
		return min(amount, domain.MaxAmount), nil, nil
	}
	_, question := k.grams(d, had.Amount, had.Unit)
	return 0, question, nil
}

// changes says what is true about a product now, but only what somebody has changed.
func (k kitchen) changes(p domain.Product, in domain.ChangeStock) string {
	var facts []string
	if in.Name != "" {
		facts = append(facts, k.l.say("that is the new name"))
	}
	if in.Left+in.Add != "" {
		facts = append(facts, k.l.say("now %s", k.l.level(p.Level())))
	}
	unit := "g"
	if p.DefaultUnit == "ml" {
		unit = "ml"
	}
	if in.Piece != "" && p.GramsPerPiece != nil {
		facts = append(facts, k.l.say("one piece has %s", domain.FormatAmount(*p.GramsPerPiece, unit)))
	}
	if in.Package != "" && p.Package != nil {
		size := domain.FormatAmount(*p.Package, p.DefaultUnit)
		if p.Pieces != nil && p.DefaultUnit != "pcs" {
			size += ", " + domain.FormatAmount(*p.Pieces, "pcs")
		}
		facts = append(facts, k.l.say("one package has %s", size))
	}
	if in.Kcal != nil || in.Protein != nil || in.Fat != nil || in.Carbs != nil || in.Fiber != nil {
		facts = append(facts, k.l.say("100 %s have %s kcal, %s g protein, %s g fat and %s g carbs", unit, number(p.Kcal), number(p.Protein), number(p.Fat), number(p.Carbs)))
	}
	return p.Name + ": " + strings.Join(facts, ", ") + "."
}

// newProduct puts something into the fridge that it does not know yet.
func (s *Actions) newProduct(ctx context.Context, k kitchen, in domain.ChangeStock) (domain.Outcome, error) {
	d := domain.ProductDraft{Name: capital(strings.TrimSpace(in.Product)), Category: cmp.Or(in.Category, "other"), StockStatus: domain.StockHave, DefaultUnit: "g"}
	if in.Piece != "" {
		grams, err := pieceWeight(in.Piece)
		if err != nil {
			return domain.Outcome{}, err
		}
		d.GramsPerPiece = grams
	}
	if _, unit, ok := domain.ParseAmount(cmp.Or(in.Add, in.Left)); ok && unit == "ml" {
		d.DefaultUnit = unit
	}
	if in.Package != "" {
		d.ReadPackage(in.Package)
	}
	if question, err := k.count(&d, in); question != nil && d.Package == nil { // a new product may have an amount that nobody knows
		d.StockStatus = domain.StockHave
	} else if err != nil {
		return domain.Outcome{}, err
	}
	origin := domain.Origin{Source: domain.SourceShopping}
	if in.Kcal != nil {
		for to, value := range map[*float64]*float64{&d.Kcal: in.Kcal, &d.Protein: in.Protein, &d.Fat: in.Fat, &d.Carbs: in.Carbs} {
			if value != nil {
				*to = *value
			}
		}
		d.Fiber, origin = in.Fiber, domain.Origin{Source: domain.SourceManual}
		if in.Estimated {
			values := domain.FoodValues{}.Settled()
			origin, d.FiberSource = domain.Origin{Source: values.Source, Confidence: values.Confidence}, values.Source
		}
	}
	p, err := s.Fridge.AddProduct(ctx, d, origin)
	return did(k.l.say("New in the fridge: %s, %s.", p.Name, k.l.level(p.Level()))), err
}

// Shop changes the shopping list, and puts what was bought into the fridge.
func (s *Actions) Shop(ctx context.Context, in domain.ChangeShopping) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	list, err := s.Fridge.stillNeeded(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	plan := shoppingPlan{restock: map[int64]string{}}
	for _, bought := range in.Bought {
		if items := k.listed(list, bought.Name); len(items) > 0 {
			plan.checked = append(plan.checked, items...)
			continue
		}
		if p := s.bought(ctx, k, bought.Name); p != nil {
			plan.restock[p.ID] = bought.Amount
		} else {
			plan.extra = append(plan.extra, wantedGoods{name: capital(bought.Name), quantity: bought.Amount, category: bought.Category})
		}
	}
	need := func(name, amount, category string, found []domain.Product) *domain.Product {
		goods, product := wantedGoods{name: capital(name), quantity: amount, category: category}, (*domain.Product)(nil)
		if len(found) == 1 {
			product, goods.product, goods.name = &found[0], &found[0].ID, spelled(name, &found[0])
		}
		if !slices.ContainsFunc(plan.add, func(other wantedGoods) bool { // "the milk is empty, get 2 l"
			return sameName(other.name, goods.name) || product != nil && other.product != nil && *other.product == product.ID
		}) {
			plan.add = append(plan.add, goods)
		}
		return product
	}
	var there []string
	for _, wanted := range in.Need {
		if k.enough(list, wanted) { // planning a recipe has put it there, for example
			there = append(there, capital(wanted.Name))
			continue
		}
		need(wanted.Name, wanted.Amount, wanted.Category, k.sameProducts(wanted.Name))
	}
	for _, out := range in.Out {
		if p := need(out, "", "", k.findProducts(out)); p != nil {
			plan.out = append(plan.out, p.ID)
		}
	}
	var gone []string
	for _, name := range in.Remove {
		items := k.items(list, name)
		if len(items) == 0 {
			return k.not("%s is not on the shopping list.", name)
		}
		for _, id := range items {
			if err := s.Fridge.RemoveFromList(ctx, id); err != nil {
				return domain.Outcome{}, err
			}
		}
		gone = append(gone, name)
	}
	update, err := s.Fridge.shop(ctx, plan, list, k.products)
	if err != nil {
		return domain.Outcome{}, err
	}
	text := k.l.shopped(update)
	if len(there) > 0 {
		text = strings.TrimSpace(text + " " + k.l.say("Already on the shopping list: %s.", strings.Join(there, ", ")))
	}
	if len(gone) > 0 {
		text = strings.TrimSpace(text + " " + k.l.say("Off the shopping list: %s.", strings.Join(gone, ", ")))
	}
	if in.Clear {
		text = strings.TrimSpace(text + " " + k.l.say("What was checked off is gone from the list."))
		if err := s.Fridge.ClearBought(ctx); err != nil {
			return domain.Outcome{}, err
		}
	}
	outcome := did(cmp.Or(text, k.l.say("I found nothing to change on the shopping list.")))
	outcome.Bought, outcome.Counted = update.Bought, update.Counted
	return outcome, nil
}

// enough reports whether the list has as much as somebody wants of something already.
func (k kitchen) enough(list []domain.ShoppingItem, wanted domain.Wanted) bool {
	ids := k.listed(list, wanted.Name)
	amount, unit, known := domain.ParseAmount(wanted.Amount)
	return slices.ContainsFunc(list, func(item domain.ShoppingItem) bool {
		if !slices.Contains(ids, item.ID) {
			return false
		}
		has, in, ok := domain.ParseAmount(item.Quantity)
		return wanted.Amount == "" || known && ok && in == unit && has >= amount
	})
}

// items returns the ids of what somebody means on the shopping list. Two recipes can need the same.
func (k kitchen) items(list []domain.ShoppingItem, said string) []int64 {
	all := make([]called, len(list))
	for i, item := range list {
		all[i] = k.called(item.Name, item.ProductID)
	}
	return idsOf(list, closest(said, all))
}

// listed is items for something new: only what is called the same counts, or has the words in its name. The wraps on the list were bought with "bread", because
// they are a "protein bread".
func (k kitchen) listed(list []domain.ShoppingItem, said string) []int64 {
	described, names := make([]called, len(list)), make([]called, len(list))
	for i, item := range list {
		described[i], names[i] = k.called(item.Name, item.ProductID), called{name: item.Name}
	}
	if found := compared(said, described, true); len(found) > 0 {
		return idsOf(list, found)
	}
	return idsOf(list, closest(said, names))
}

func idsOf(list []domain.ShoppingItem, places []int) (ids []int64) {
	for _, at := range places {
		ids = append(ids, list[at].ID)
	}
	return ids
}
