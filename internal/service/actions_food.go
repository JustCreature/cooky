package service

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// eater is a person with what they had.
type eater struct {
	person string
	had    domain.Had
}

const rightAmount = "=" // the diary is right about this person

// readEaters returns those who have said how much, and those who have not.
func readEaters(person1, person2 string) (all []eater, unsaid []string) {
	for i, said := range []string{person1, person2} {
		if said = strings.TrimSpace(said); said == "" || said == rightAmount { // nothing is different about them
			continue
		}
		had, ok := domain.ParseHad(said)
		if !ok {
			had, ok = domain.Rest(said, []string{person2, person1}[i])
		}
		if ok {
			all = append(all, eater{domain.People[i], had})
		} else {
			unsaid = append(unsaid, domain.People[i])
		}
	}
	return all, unsaid
}

// Eat logs what people have eaten. What the diary has already for this person, food and meal changes to the new amount, unless it was a second portion: people
// report the same meal several times, and correct what they have said.
func (s *Actions) Eat(ctx context.Context, in domain.Eat) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	if in.Date = cmp.Or(in.Date, k.today); in.Date > k.today {
		return k.not("That day has not come yet, so nothing is in the diary.")
	}
	before, err := s.lastTime(ctx, k, in)
	if err != nil {
		return domain.Outcome{}, err
	}
	in.Person1, in.Person2 = asBefore(in.Person1, domain.People[0], before), asBefore(in.Person2, domain.People[1], before)
	all, unsaid := readEaters(in.Person1, in.Person2)
	for _, said := range []string{in.Person1, in.Person2} { // a list of ingredients, for example of the recipe that they have just talked about
		if _, ok := domain.ParseHad(said); !ok && len(strings.Fields(said)) > 3 {
			return domain.Outcome{}, fmt.Errorf("%w: %q is not one amount. Each food is an eat of its own, and what goes into a recipe is for change_recipe", domain.ErrInvalid, said)
		}
	}
	if len(all)+len(unsaid) == 0 {
		return k.not("Who has eaten it, and how much?")
	}
	if len(unsaid) == 0 && !slices.ContainsFunc(all, func(e eater) bool { return !e.had.Nothing() }) {
		return s.CorrectMeal(ctx, domain.CorrectMeal{Food: in.Food, Meal: in.Meal, Date: in.Date, Person1: in.Person1, Person2: in.Person2})
	}
	all = slices.DeleteFunc(all, func(e eater) bool { return e.had.Nothing() }) // "and Kim had none"
	packaged := in.Package != nil || in.Values != nil && in.Values.Source == domain.SourceLabel
	var found []food
	if !in.Elsewhere {
		found = fitting(k.find(in.Food), all)
		if len(found) == 0 && in.Values == nil && !packaged {
			if p := s.recognise(ctx, k, in.Food); p != nil {
				found = []food{{product: p}}
			}
		}
	}
	if len(found) > 1 {
		return k.which(namesOf(found))
	}
	name := in.Food
	if len(found) == 1 {
		name = found[0].name()
	}
	if len(unsaid) > 0 {
		return domain.Outcome{Text: k.reminds(before) + k.l.say("How much of %s did %s have?", name, k.people(unsaid))}, nil
	}
	day, err := s.Macros.Day(ctx, in.Date)
	if err != nil {
		return domain.Outcome{}, err
	}
	b := &bite{Actions: s, k: k, day: day, all: all, in: in}
	switch {
	case len(found) == 1 && found[0].recipe != nil:
		return b.recipe(ctx, *found[0].recipe)
	case packaged:
		return b.packaged(ctx, found)
	case len(found) == 1:
		return b.product(ctx, *found[0].product)
	}
	return b.estimated(ctx)
}

// fitting chooses between a product and a recipe with similar names by what people had of it: 100 g of a product, or 50% of a dish.
func fitting(found []food, all []eater) []food {
	if len(found) < 2 {
		return found
	}
	dish := !slices.ContainsFunc(all, func(e eater) bool { return e.had.Percent == 0 && e.had.Unit != domain.InPortions })
	rest := slices.DeleteFunc(slices.Clone(found), func(f food) bool { return (f.recipe != nil) != dish })
	if len(rest) == 1 {
		return rest
	}
	return found
}

// bite is some food that people have eaten together.
type bite struct {
	*Actions
	k   kitchen
	day []domain.MacroEntry
	all []eater
	in  domain.Eat

	told     []told
	receipts []domain.Receipt
	left     string // of a product, afterwards
	but      string // what is different about a dish, such as "without cheddar"
}

// before returns what the diary has already of the same food for this person at this meal.
func (b *bite) before(person string, same func(domain.MacroEntry) bool) []domain.MacroEntry {
	return slices.DeleteFunc(slices.Clone(b.day), func(e domain.MacroEntry) bool { return e.Person != person || e.Meal != b.in.Meal || !same(e) })
}

// atFirst is a product with what was there before a meal, for percentages: when somebody corrects one, or tells later what the other person had, it is still
// about the same whole. A second portion is from what is left.
func (b *bite) atFirst(p domain.Product, meal string) domain.Product {
	if p.Quantity == nil || b.in.Again {
		return p
	}
	there := *p.Quantity
	for _, e := range b.day {
		if e.Meal == meal && e.ProductID != nil && *e.ProductID == p.ID {
			taken, _ := p.InUnit(e.Taken, "g")
			there += taken
		}
	}
	p.Quantity = &there
	return p
}

// lessFirst is the order in which the diary changes for these people. Whoever had less than it says comes first, so that the fridge has something again for
// whoever had more. More is how many grams that is, and less than 0 when it was less.
func lessFirst(people int, more func(i int) float64) []int {
	order, by := make([]int, people), make([]float64, people)
	for i := range order {
		order[i], by[i] = i, more(i)
	}
	slices.SortStableFunc(order, func(x, y int) int { return cmp.Compare(by[x], by[y]) })
	return order
}

func eatenIn(entries []domain.MacroEntry) (grams float64) {
	for _, e := range entries {
		grams += e.Eaten
	}
	return grams
}

// put makes the diary say what a person had. Entries is what it says now, isIt whether that is right already, and log and change make it right.
func (b *bite) put(ctx context.Context, entries []domain.MacroEntry, isIt func(domain.MacroEntry) bool, log func() (domain.LoggedEntry, error), change func(domain.MacroEntry) (domain.Receipt, error)) error {
	if b.in.Again || len(entries) == 0 {
		logged, err := log()
		if err == nil {
			b.note(told{lineLogged, logged.Line(), ""}, logged.Receipt)
			b.left = logged.Left
		}
		return err
	}
	last := entries[len(entries)-1]
	if len(entries) == 1 && isIt(last) {
		b.told = append(b.told, told{lineKnown, last.Line(), ""})
		return nil
	}
	receipt, err := change(last)
	if err != nil {
		return err
	}
	was := []string{}
	for i, e := range entries {
		if was = append(was, e.Amount); i < len(entries)-1 { // the amount is all of it, also when there was a second portion before
			gone, err := b.Macros.Remove(ctx, e.ID)
			if err != nil {
				return err
			}
			receipt.Fridge = append(receipt.Fridge, gone.Fridge...)
		}
	}
	line := receipt.Entries[0]
	b.note(told{lineChanged, line, strings.Join(was, " + ")}, receipt)
	return nil
}

func (b *bite) note(t told, r domain.Receipt) {
	b.told, b.receipts = append(b.told, t), append(b.receipts, r)
}

// outcome tells what is in the diary now. An error after the first person must not hide that.
func (b *bite) outcome(err error) (domain.Outcome, error) {
	if err != nil && len(b.told) == 0 {
		return domain.Outcome{}, err
	}
	slices.SortStableFunc(b.told, func(x, y told) int { return strings.Compare(x.line.Person, y.line.Person) })
	text := b.k.tell(b.told, b.but, b.receipts)
	if why, known := said(err); known {
		text += " " + b.k.l.say("The rest did not work: %s.", why)
	} else if err != nil {
		return domain.Outcome{}, err
	}
	return did(text, b.receipts...), nil
}

// product logs something from the fridge.
func (b *bite) product(ctx context.Context, p domain.Product) (domain.Outcome, error) {
	if b.in.Piece != "" {
		grams, err := pieceWeight(b.in.Piece)
		if err != nil {
			return domain.Outcome{}, err
		}
		if p, err = b.Fridge.ChangeProduct(ctx, p.ID, domain.ProductChange{GramsPerPiece: grams}); err != nil {
			return domain.Outcome{}, err
		}
	}
	if !p.HasNutrition() {
		values, ok := b.in.Values.Per100()
		if !ok {
			food, err := b.Estimates.Of(ctx, p.Name)
			if err != nil {
				return domain.Outcome{}, err
			}
			values = valuesOf(food)
		}
		var err error
		if p, err = b.Fridge.ChangeProduct(ctx, p.ID, domain.ProductChange{
			Kcal: &values.Kcal, Protein: &values.Protein, Fat: &values.Fat, Carbs: &values.Carbs, Fiber: values.Fiber, Source: values.Source, Confidence: values.Confidence,
		}); err != nil {
			return domain.Outcome{}, err
		}
	}
	type amount struct {
		amount, grams float64
		unit          string
	}
	portions := make([]amount, len(b.all))
	for i, e := range b.all { // before anything is logged, so that never only one of them has eaten
		had, unit, question := b.k.amountOf(b.atFirst(p, b.in.Meal), e.had, b.in.Shared)
		if question != nil {
			return *question, nil
		}
		_, grams, err := portionOf(p.ProductDraft, domain.NewEntry{Amount: had, Unit: unit})
		if err != nil {
			return domain.Outcome{}, err
		}
		portions[i] = amount{had, grams, unit}
	}
	before := func(i int) []domain.MacroEntry {
		return b.before(b.all[i].person, func(o domain.MacroEntry) bool { return o.ProductID != nil && *o.ProductID == p.ID })
	}
	var err error
	for _, i := range lessFirst(len(b.all), func(i int) float64 { return portions[i].grams - eatenIn(before(i)) }) {
		e, had, entries := b.all[i], portions[i], before(i)
		if err = b.put(ctx, entries, func(o domain.MacroEntry) bool { return same(o.Eaten, had.grams) }, func() (domain.LoggedEntry, error) {
			return b.Macros.Log(ctx, domain.NewEntry{Date: b.in.Date, Person: e.person, Meal: b.in.Meal, ProductID: p.ID, Amount: had.amount, Unit: had.unit})
		}, func(o domain.MacroEntry) (domain.Receipt, error) {
			return b.Macros.Correct(ctx, o.ID, domain.EntryChange{Quantity: &had.amount, Unit: had.unit})
		}); err != nil {
			break
		}
	}
	return b.outcome(err)
}

// recipe logs a part of a dish.
func (b *bite) recipe(ctx context.Context, r domain.RecipeSummary) (domain.Outcome, error) {
	percents := make([]float64, len(b.all))
	for i, e := range b.all {
		switch {
		case e.had.Percent > 0:
			percents[i] = e.had.Percent
		case e.had.Unit == domain.InPortions || e.had.Unit == "pcs" || e.had.Unit == "" && e.had.Amount <= float64(r.Servings):
			percents[i] = min(100, 100*e.had.Amount/float64(max(1, r.Servings)))
		default: // nobody knows what the cooked dish weighs
			return b.k.not("What part of all of %s did %s have, in percent?", r.Title, b.k.people([]string{e.person}))
		}
	}
	var err error
	for i, e := range b.all {
		entries := b.before(e.person, func(o domain.MacroEntry) bool { return o.RecipeID != nil && *o.RecipeID == r.ID })
		if err = b.put(ctx, entries, func(o domain.MacroEntry) bool { return same(100*o.Portion, percents[i]) }, func() (domain.LoggedEntry, error) {
			return b.Macros.Log(ctx, domain.NewEntry{Date: b.in.Date, Person: e.person, Meal: b.in.Meal, RecipeID: r.ID, Percent: &percents[i]})
		}, func(o domain.MacroEntry) (domain.Receipt, error) {
			return b.Macros.Correct(ctx, o.ID, domain.EntryChange{Percent: &percents[i]})
		}); err != nil {
			break
		}
	}
	return b.outcome(err)
}

// valuesOf are the values of an estimate, for 100 g.
func valuesOf(e domain.Estimate) domain.FoodValues {
	return domain.FoodValues{
		Of: "100 g", GivenMacros: domain.GivenMacros{Kcal: e.Kcal, Protein: e.Protein, Fat: e.Fat, Carbs: e.Carbs, Fiber: &e.Fiber}, Source: domain.SourceEstimate, Confidence: &e.Confidence,
	}
}

// estimated logs food that the fridge does not know, from the values of a usual amount of it. Without them, the app estimates it itself: nobody should have to
// know the calories of a döner before it can be in the diary.
func (b *bite) estimated(ctx context.Context) (domain.Outcome, error) {
	values := domain.FoodValues{}
	if b.in.Values != nil {
		values = b.in.Values.Settled()
	}
	var known *domain.FoodValues
	if b.in.Values == nil || values.Source == domain.SourceEstimate && !values.Seen {
		var err error
		if known, err = b.known(ctx); err != nil {
			return domain.Outcome{}, err
		}
	}
	switch {
	case known != nil:
		values, b.in.Values = *known, nil
	case b.in.Values == nil:
		measures := make([]string, len(b.all))
		for i, e := range b.all {
			measures[i] = b.counted(e.had)
		}
		food, err := b.Estimates.Of(ctx, b.in.Food, measures...)
		if err != nil {
			return domain.Outcome{}, err
		}
		values = valuesOf(food)
	}
	of, ok := domain.ParseHad(values.Of)
	if !ok || of.Nothing() || of.Percent > 0 {
		of = domain.Had{Amount: 1, Unit: "pcs"}
	}
	servings := make([]serving, len(b.all))
	for i, e := range b.all { // before anything is logged, so that never only one of them has eaten
		times, amount, question, err := b.servingOf(ctx, e.had, of)
		if question != nil || err != nil {
			return *cmp.Or(question, &domain.Outcome{}), err
		}
		servings[i] = serving{times, amount}
	}
	var err error
	for i, e := range b.all {
		times, amount := servings[i].times, servings[i].amount
		entries := b.before(e.person, func(o domain.MacroEntry) bool {
			return o.ProductID == nil && o.DishID == nil && sameName(o.Name, b.in.Food)
		})
		log := func() (domain.LoggedEntry, error) {
			had := values.Times(times)
			return b.Macros.Log(ctx, domain.NewEntry{
				Date: b.in.Date, Person: e.person, Meal: b.in.Meal, Name: capital(b.in.Food), Macros: &had, Portion: amount, Source: values.Source, Confidence: values.Confidence,
			})
		}
		if err = b.put(ctx, entries, func(o domain.MacroEntry) bool {
			return o.Amount == amount && (values.Source == domain.SourceEstimate || same(o.Kcal, values.Times(times).Kcal))
		}, log, func(o domain.MacroEntry) (domain.Receipt, error) {
			logged, err := log() // first, because it can be refused
			if err == nil {
				_, err = b.Macros.Remove(ctx, o.ID)
				logged.Similar = slices.DeleteFunc(logged.Similar, func(l domain.EatenLine) bool { return l.ID == o.ID })
			}
			return logged.Receipt, err
		}); err != nil {
			break
		}
	}
	return b.outcome(err)
}

// serving is how many times a person had the amount that some values are of, and what the diary says about it.
type serving struct {
	times  float64
	amount string
}

// counted is the name that an estimate has for what somebody counts: a slice is no whole pizza, and 60% are of a whole chicken, and not of what one person gets.
func (b *bite) counted(had domain.Had) string {
	word := had.Word
	if had.Percent > 0 {
		whole, shared := domain.ParseHad(b.in.Shared)
		pieces := slices.ContainsFunc(b.all, func(e eater) bool { return e.had.Unit == "pcs" && b.measure(e.had.Word) == "" }) // one döner for Alex, and half a one for Kim
		if word = "whole"; pieces || shared && whole.Percent == 0 {
			word = ""
		}
	}
	if word = b.measure(word); word == "" {
		return b.in.Food
	}
	return fmt.Sprintf("%s, 1 %s", b.in.Food, word)
}

// servingOf compares what somebody had with the amount that the values are of. 40% of a brisket is nothing that 100 g can answer: once, that was 40 g of it.
func (b *bite) servingOf(ctx context.Context, had, of domain.Had) (times float64, amount string, question *domain.Outcome, err error) {
	times, amount = had.Of(of)
	grams, weighed := domain.ProductDraft{}.Grams(of.Amount, of.Unit) // of the values
	usual := weighed && of.Amount == 100
	if times > 0 && (had.Percent == 0 || !usual) {
		return times, amount, nil, nil
	}
	said := strings.TrimSpace(fmt.Sprintf("%g %s", had.Amount, cmp.Or(had.Word, had.Unit)))
	if !weighed && had.Word != "" && of.Amount > 0 { // a plate, and the values of one as it is usually served
		return had.Amount / of.Amount, said, nil, nil
	}
	size := func(had domain.Had) (float64, bool) { // in grams
		if grams, ok := (domain.ProductDraft{}).Grams(had.Amount, had.Unit); ok {
			return grams, true
		}
		food, err := b.Estimates.Of(ctx, b.counted(had))
		if err != nil {
			slog.WarnContext(ctx, "nobody knows what one of it weighs", "err", err) // then the person is asked
		}
		if said, err := pieceWeight(b.in.Piece); err == nil {
			food.Piece = *said
		}
		if had.Unit == "" || had.Unit == domain.InPortions || had.Word != "" || had.Percent > 0 {
			had.Unit = "pcs"
		}
		return food.Food().Grams(had.Amount, had.Unit)
	}
	whole, shared := domain.ParseHad(b.in.Shared)
	switch {
	case had.Percent > 0 && shared && whole.Percent == 0:
	case had.Percent > 0 && b.in.Values != nil: // whoever knows the values has also seen the food
		return 0, "", nil, fmt.Errorf("%w: these values are of 100 g, and nobody can say what %g%% of it is. Send in shared how much all of it was, such as 1200 g, estimated when nobody has said it", domain.ErrInvalid, had.Percent)
	case had.Percent > 0:
		whole = domain.Had{Percent: had.Percent, Amount: 1} // the percentage says that this is about a whole one
	}
	if had.Percent > 0 {
		if all, known := size(whole); known && all > 0 {
			return all * had.Percent / 100 / grams, amount, nil, nil
		}
		asked, _ := b.k.not("How much was all of the %s, in grams?", b.in.Food)
		return 0, "", &asked, nil
	}
	if weighed || of.Amount == 1 { // pieces, and values of grams, or the other way round
		mine, known := size(had)
		if !weighed {
			grams, weighed = size(of)
		}
		if known && weighed && mine > 0 && grams > 0 {
			return mine / grams, said, nil, nil
		}
	}
	asked, _ := b.k.not("How many grams of %s was that?", b.in.Food)
	return 0, "", &asked, nil
}

// packaged logs food of which somebody has seen the package. The fridge learns what it says.
func (b *bite) packaged(ctx context.Context, found []food) (domain.Outcome, error) {
	pack := domain.EatenPackage{}
	if b.in.Package != nil {
		pack = *b.in.Package
	}
	id := int64(0)
	if len(found) == 1 {
		id = found[0].product.ID
	}
	known, err := b.Scanner.Known(ctx, id, pack.Barcode)
	if err != nil {
		return domain.Outcome{}, err
	}
	if _, weighed := b.in.Values.Per100(); known == nil && b.in.Values != nil && !weighed && b.in.Values.Source != domain.SourceLabel {
		return b.estimated(ctx) // one chocolate bar, and no table: its weight does not matter, so nobody has to say it
	}
	seen := domain.Product{ProductDraft: domain.ProductDraft{Name: b.in.Food, DefaultUnit: "g"}}
	if known != nil && known.HasNutrition() {
		seen = *known
	}
	seen.ReadPackage(pack.Holds)
	if seen.Package == nil && known == nil && pack.Barcode != "" { // for half of it, nobody has to read the size
		if facts, err := b.Scanner.Barcode(ctx, pack.Barcode); err == nil {
			seen.Package, seen.Pieces, seen.GramsPerPiece, seen.DefaultUnit = facts.Draft.Package, facts.Draft.Pieces, facts.Draft.GramsPerPiece, facts.Draft.DefaultUnit
			b.Scanner.uploads.Remove(ctx, facts.Draft.Image) // the package gets its own
		}
	}
	entry := domain.NewEntry{Date: b.in.Date, Meal: b.in.Meal, ProductID: id, Name: b.in.Food, Barcode: pack.Barcode, Category: pack.Category, Image: pack.Photo, Photos: pack.Photos}
	if values, ok := b.in.Values.Per100(); ok {
		entry.Per100, entry.Source, entry.Confidence = &values.GivenMacros, values.Source, values.Confidence
	}
	if seen.DefaultUnit != "pcs" && seen.Package != nil {
		entry.Package = *seen.Package
	}
	if seen.Pieces != nil {
		entry.Pieces = *seen.Pieces
	}
	entries := make([]domain.NewEntry, len(b.all))
	for i, e := range b.all {
		amount, unit, question := b.k.amountOf(b.atFirst(seen, b.in.Meal), e.had, b.in.Shared)
		if question != nil {
			return *question, nil
		}
		entries[i] = entry
		entries[i].Person, entries[i].Amount, entries[i].Unit = e.person, amount, unit
	}
	before := func(i int) []domain.MacroEntry {
		if known == nil {
			return nil
		}
		return b.before(b.all[i].person, func(o domain.MacroEntry) bool { return o.ProductID != nil && *o.ProductID == known.ID })
	}
	grams := func(i int) float64 {
		grams, _ := seen.Grams(entries[i].Amount, entries[i].Unit)
		return grams
	}
	for _, i := range lessFirst(len(b.all), func(i int) float64 { return grams(i) - eatenIn(before(i)) }) {
		n, grams := entries[i], grams(i)
		if err = b.put(ctx, before(i), func(o domain.MacroEntry) bool { return same(o.Eaten, grams) }, func() (domain.LoggedEntry, error) { return b.Macros.Log(ctx, n) }, func(o domain.MacroEntry) (domain.Receipt, error) {
			return b.Macros.Correct(ctx, o.ID, domain.EntryChange{Quantity: &n.Amount, Unit: n.Unit})
		}); err != nil {
			break
		}
	}
	outcome, err := b.outcome(err)
	if err == nil && b.left != "" { // they know better how much that is
		outcome.Text += " " + b.k.l.say("The fridge says now: %s.", b.k.l.level(b.left))
	}
	return outcome, err
}
