package service

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// CorrectMeal corrects what the diary says: what somebody really had, what was in a dish, or whose, when and which food it was.
func (s *Actions) CorrectMeal(ctx context.Context, in domain.CorrectMeal) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	all, unsaid := readEaters(in.Person1, in.Person2)
	if len(unsaid) > 0 {
		return k.not("How much of %s did %s have?", cmp.Or(in.Part, in.Food), k.people(unsaid))
	}
	if wholeOf(in.Part, in.Food) {
		in.Part = ""
	}
	by, ok := percentMore(in.KcalBy)
	if !ok {
		return domain.Outcome{}, fmt.Errorf("%w: kcal_by must be like -30%% or +20%%, and not %q", domain.ErrInvalid, in.KcalBy)
	}
	entries, part, question, err := s.logged(ctx, k, in, all)
	if question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	if len(entries) == 0 { // the assistant knows better what else they can mean
		return domain.Outcome{}, fmt.Errorf("%w: the diary of %s has no %q. When nobody has logged it yet, use eat. Otherwise tell them that it is not there", domain.ErrNotFound, cmp.Or(in.Date, k.today), in.Food)
	}
	if wholeOf(in.Part, entries[0].Name) {
		in.Part = ""
	}
	in.Part = cmp.Or(in.Part, part)
	if len(all) > 1 || in.ToPerson+in.ToMeal+in.ToDate+in.ToFood+in.KcalBy != "" || in.Kcal != nil { // "Kim had none" is true already when the diary has nothing for Kim
		all = slices.DeleteFunc(all, func(e eater) bool {
			return e.had.Nothing() && !slices.ContainsFunc(entries, func(o domain.MacroEntry) bool { return o.Person == e.person })
		})
	}
	if in.ToPerson != "" && in.Person1 == rightAmount && in.Person2 == rightAmount && slices.ContainsFunc(entries, func(e domain.MacroEntry) bool { return e.Person != entries[0].Person }) {
		return domain.Outcome{}, fmt.Errorf("%w: = says that the diary is right about both, and to_person would give everything to one of them. When only the calories are wrong, send kcal_by or kcal instead. When one of them had none, send 0 for that person", domain.ErrInvalid)
	}
	day, err := s.Macros.Day(ctx, entries[0].Date)
	if err != nil {
		return domain.Outcome{}, err
	}
	b := &bite{Actions: s, k: k, all: all, day: day}
	in.ToPerson = cmp.Or(in.ToPerson, b.swapped(entries))
	still := ""
	if in.Part == "" && in.ToPerson == "" {
		all, still = k.spare(all, entries)
		b.all = all
	}
	if part, known := k.partOf(entries[0], in.Part); known && len(all) > 0 && in.PartAmount != "" {
		if !k.nothingNew(entries, part, in.PartAmount) {
			return domain.Outcome{}, fmt.Errorf("%w: nothing has changed. part_amount is how much %s was in the whole dish, and the diary has %.0f g. When that is right, leave it out. Otherwise correct it first, without person1 and person2, and then what each of them had", domain.ErrInvalid, part.Name, part.InDish)
		}
		in.PartAmount = ""
	}
	if in.Part != "" {
		in.ToPerson = ""
	}
	switch {
	case in.Part != "" && in.PartAmount != "": // for everybody who ate of it
	case in.ToPerson != "":
		others := slices.DeleteFunc(slices.Clone(entries), func(e domain.MacroEntry) bool { return e.Person == in.ToPerson })
		if len(others) == 0 && in.ToMeal+in.ToDate+in.ToFood == "" {
			for _, e := range entries {
				b.told = append(b.told, told{lineKnown, e.Line(), ""})
			}
			return b.outcome(nil)
		}
		if len(others) > 0 {
			entries = others
		}
	case len(all) > 0:
		for _, e := range all {
			if !e.had.Nothing() && !slices.ContainsFunc(entries, func(o domain.MacroEntry) bool { return o.Person == e.person }) {
				return domain.Outcome{}, fmt.Errorf("%w: the diary has %s only for %s, and nothing has changed. Use eat for what %s had, or to_person when it was somebody else", domain.ErrInvalid, entries[0].Name, k.names[entries[0].Person], k.names[e.person])
			}
		}
		if entries = slices.DeleteFunc(entries, func(e domain.MacroEntry) bool { return b.had(e.Person) == nil }); len(entries) == 0 {
			return k.not("The diary has no %s for %s.", in.Food, k.people([]string{all[0].person}))
		}
	}
	meals := []string{}
	for _, e := range entries {
		if name := k.l.say(e.Meal); !slices.Contains(meals, name) {
			meals = append(meals, name)
		}
	}
	if len(meals) > 1 {
		return k.which(meals)
	}
	switch {
	case in.Part != "":
		return b.part(ctx, entries, in)
	case in.ToFood != "":
		return b.other(ctx, entries, in)
	case in.ToPerson+in.ToMeal+in.ToDate+in.KcalBy == "" && in.Kcal == nil && len(all) == 0:
		return domain.Outcome{}, fmt.Errorf("%w: say what was different", domain.ErrInvalid)
	}
	for _, i := range lessFirst(len(entries), func(i int) float64 { return b.growth(entries[i]) }) {
		if in.KcalBy != "" {
			in.Kcal = new(math.Round(entries[i].Kcal * by))
		}
		question, wrong := b.correct(ctx, entries[i], in)
		if question != nil {
			return *question, nil
		}
		if err = wrong; err != nil {
			break
		}
	}
	outcome, err := b.outcome(err)
	outcome.Text = strings.TrimSpace(outcome.Text + " " + still)
	return outcome, err
}

// spare keeps what the diary has for one person when a correction is about the other one. "Alex only had 50 g": some models also say that Kim had none, and
// then the breakfast of Kim was gone. The question is for the case that it is true, and "no" has to mean that it stays. It is clear when somebody had all of a dish.
func (k kitchen) spare(all []eater, entries []domain.MacroEntry) (rest []eater, question string) {
	of := func(person string) int {
		return slices.IndexFunc(entries, func(e domain.MacroEntry) bool { return e.Person == person })
	}
	if !slices.ContainsFunc(all, func(e eater) bool { return !e.had.Nothing() && e.had.Percent != 100 && of(e.person) >= 0 }) {
		return all, ""
	}
	for _, e := range all {
		if at := of(e.person); at >= 0 && e.had.Nothing() {
			question = k.l.say("%s is still in the diary with %s. Shall I remove that as well?", k.names[e.person], entries[at].Amount)
			continue
		}
		rest = append(rest, e)
	}
	return rest, question
}

// wholeOf reports whether what a model calls an ingredient is all of the food. Some cannot leave that empty, and write "all of it", "0", or the food once more.
func wholeOf(part, food string) bool {
	had, ok := domain.ParseHad(part)
	return ok && (had.Percent == 100 || had.Nothing()) || part != "" && (sameName(part, food) || domain.Misspelled(part, food))
}

// nothingNew reports whether an amount of an ingredient is in the diary already. "Alex left the fries": some models also say how much there was in the dish, or
// how much the other one had.
func (k kitchen) nothingNew(entries []domain.MacroEntry, part domain.DishPart, amount string) bool {
	had, ok := domain.ParseHad(amount)
	if !ok {
		return false
	}
	grams, question := k.grams(k.draft(part), had.Amount, cmp.Or(had.Unit, "g"))
	return question == nil && (same(grams, part.InDish) || slices.ContainsFunc(entries, func(e domain.MacroEntry) bool { return same(grams, part.InDish*e.Portion) }))
}

// swapped returns who has really eaten something when only the other person has it in the diary, and had none of it.
func (b *bite) swapped(entries []domain.MacroEntry) string {
	for _, e := range b.all {
		if !e.had.Nothing() && !slices.ContainsFunc(entries, func(o domain.MacroEntry) bool {
			had := b.had(o.Person)
			return o.Person == e.person || had == nil || !had.Nothing()
		}) {
			return e.person
		}
	}
	return ""
}

// had returns what somebody has said about a person, or nil.
func (b *bite) had(person string) *domain.Had {
	if at := slices.IndexFunc(b.all, func(e eater) bool { return e.person == person }); at >= 0 {
		return &b.all[at].had
	}
	return nil
}

// logged returns the entries that somebody means. When that is an ingredient of a dish, the part is its name: "Alex did not eat the fries".
func (s *Actions) logged(ctx context.Context, k kitchen, in domain.CorrectMeal, all []eater) (entries []domain.MacroEntry, part string, question *domain.Outcome, err error) {
	dates := []string{in.Date}
	if in.Date == "" { // in the morning, people talk about the dinner of yesterday
		dates = []string{k.today, k.now.AddDate(0, 0, -1).Format(time.DateOnly)}
	}
	for _, date := range dates {
		day, err := s.Macros.Day(ctx, date)
		if err != nil {
			return nil, "", nil, err
		}
		day = slices.DeleteFunc(day, func(e domain.MacroEntry) bool { return in.Meal != "" && e.Meal != in.Meal })
		var names []called
		var places []int
		for i, e := range day {
			names, places = append(names, k.called(e.Name, e.ProductID)), append(places, i)
		}
		for i, e := range day {
			for _, p := range e.Parts {
				if in.Part == "" {
					names, places = append(names, k.called(p.Name, p.ProductID)), append(places, i)
				}
			}
		}
		var dishes []domain.MacroEntry
		for _, at := range closest(in.Food, names) {
			if e := day[places[at]]; at < len(day) {
				entries = append(entries, e)
			} else {
				dishes, part = append(dishes, e), names[at].name
			}
		}
		amount := func(e eater) bool { return e.had.Amount > 0 }
		switch {
		case len(dishes) == 0 && len(entries) == 0:
			continue
		case len(dishes) == 0 || len(entries) > 0 && (len(all) == 0 || slices.ContainsFunc(all, func(e eater) bool { return e.had.Percent > 0 })): // people talk of parts of a dish, and of grams of an ingredient
			return entries, "", nil, nil
		case len(entries) == 0 || slices.ContainsFunc(all, amount):
			return dishes, part, nil, nil
		}
		asked, _ := k.which([]string{entries[0].Name, k.l.say("only the %s in it", part)})
		return nil, "", &asked, nil
	}
	if in.Meal != "" { // it is at another meal, and the answer says at which
		in.Meal = ""
		return s.logged(ctx, k, in, all)
	}
	return nil, "", nil, nil
}

// called returns the words for something that can be a product.
func (k kitchen) called(name string, product *int64) called {
	if p := k.productOf(product); p != nil {
		known := productCalled(*p)
		return called{name, append(known.words, p.Name)}
	}
	return called{name: name}
}

func (k kitchen) productOf(id *int64) *domain.Product {
	if at := slices.IndexFunc(k.products, func(p domain.Product) bool { return id != nil && *id == p.ID }); at >= 0 {
		return &k.products[at]
	}
	return nil
}

// partOf returns the ingredient of a dish that somebody means.
func (k kitchen) partOf(e domain.MacroEntry, said string) (domain.DishPart, bool) {
	all := make([]called, len(e.Parts))
	for i, p := range e.Parts {
		all[i] = k.called(p.Name, p.ProductID)
	}
	if found := closest(said, all); len(found) == 1 {
		return e.Parts[found[0]], true
	}
	return domain.DishPart{}, false
}

// correct changes one entry, or removes it.
func (b *bite) correct(ctx context.Context, e domain.MacroEntry, in domain.CorrectMeal) (*domain.Outcome, error) {
	change, was := domain.EntryChange{Person: in.ToPerson, Meal: in.ToMeal, Date: in.ToDate}, ""
	had := b.had(e.Person)
	if in.ToPerson != "" && in.ToPerson != e.Person { // what the right person had, and nothing was for the wrong one
		had = b.had(in.ToPerson)
	}
	if had != nil {
		if had.Nothing() {
			receipt, err := b.Macros.Remove(ctx, e.ID)
			if err == nil {
				b.note(told{lineRemoved, *receipt.Removed, ""}, receipt)
			}
			return nil, err
		}
		was = e.Amount
		if question, err := b.resize(e, *had, &change); question != nil || err != nil {
			return question, err
		}
	}
	if in.Kcal != nil { // these are the values of what they have really had, so the amount does not change them again
		change = domain.EntryChange{Person: in.ToPerson, Meal: in.ToMeal, Date: in.ToDate, Macros: typedOver(e, in)}
	}
	if had == nil && in.Kcal == nil && cmp.Or(in.ToPerson, e.Person) == e.Person && cmp.Or(in.ToMeal, e.Meal) == e.Meal && cmp.Or(in.ToDate, e.Date) == e.Date {
		b.told = append(b.told, told{lineKnown, e.Line(), ""}) // "changed" would be a lie
		return nil, nil
	}
	receipt, err := b.Macros.Correct(ctx, e.ID, change)
	if err == nil {
		b.note(told{lineChanged, receipt.Entries[0], was}, receipt)
	}
	return nil, err
}

// percentMore reads "-30%" as 0.7. An empty text changes nothing.
func percentMore(text string) (times float64, ok bool) {
	text = strings.ReplaceAll(strings.TrimSpace(text), " ", "")
	if text == "" {
		return 1, true
	}
	percent, err := strconv.ParseFloat(strings.Replace(strings.TrimSuffix(text, "%"), ",", ".", 1), 64)
	times = 1 + percent/100
	return times, err == nil && strings.HasSuffix(text, "%") && times > 0 && times <= 10
}

// typedOver are the values that a person knows better. Nutrients that they do not mention change with the calories.
func typedOver(e domain.MacroEntry, in domain.CorrectMeal) *domain.GivenMacros {
	values := domain.GivenMacros{Kcal: *in.Kcal}
	if e.Kcal > 0 {
		values.Protein, values.Fat, values.Carbs = e.Protein**in.Kcal/e.Kcal, e.Fat**in.Kcal/e.Kcal, e.Carbs**in.Kcal/e.Kcal
	}
	for to, typed := range map[*float64]*float64{&values.Protein: in.Protein, &values.Fat: in.Fat, &values.Carbs: in.Carbs} {
		if typed != nil {
			*to = *typed
		}
	}
	return &values
}

// resize says what has to change about an entry so that it is about another amount.
func (b *bite) resize(e domain.MacroEntry, had domain.Had, change *domain.EntryChange) (*domain.Outcome, error) {
	p := b.k.productOf(e.ProductID)
	switch {
	case e.DishID != nil && had.Percent > 0:
		change.Percent = &had.Percent
		return nil, nil
	case p != nil && e.Eaten > 0:
		amount, unit, question := b.k.amountOf(b.atFirst(*p, e.Meal), had, "")
		change.Quantity, change.Unit = &amount, unit
		return question, nil
	}
	before, ok := domain.ParseHad(e.Amount)
	if !ok || before.Nothing() {
		before = domain.Had{Percent: 100}
	}
	times := had.Percent / 100
	if before.Percent > 0 {
		times = had.Percent / before.Percent
	} else if had.Percent == 0 {
		times, _ = had.Of(before)
	}
	if times <= 0 {
		return nil, fmt.Errorf("%w: the diary has %s of %s, so say the new amount in the same way, or in percent", domain.ErrInvalid, cmp.Or(e.Amount, "all"), e.Name)
	}
	change.Times = &times
	return nil, nil
}

// growth is how many grams of a product more somebody had than the diary says.
func (b *bite) growth(e domain.MacroEntry) float64 {
	had, p := b.had(e.Person), b.k.productOf(e.ProductID)
	if had == nil || p == nil {
		return 0
	}
	if had.Nothing() {
		return -e.Eaten
	}
	var change domain.EntryChange
	if question, err := b.resize(e, *had, &change); question != nil || err != nil || change.Quantity == nil {
		return 0
	}
	grams, _ := p.Grams(*change.Quantity, change.Unit)
	return grams - e.Eaten
}

// part corrects one ingredient of a dish: what was in all of it, or only what one person had of that.
func (b *bite) part(ctx context.Context, entries []domain.MacroEntry, in domain.CorrectMeal) (domain.Outcome, error) {
	e := entries[0]
	if e.DishID == nil {
		return domain.Outcome{}, fmt.Errorf("%w: %s is no dish with ingredients", domain.ErrInvalid, e.Name)
	}
	part, known := b.k.partOf(e, in.Part)
	if !known && len(b.all) > 0 && in.PartAmount == "" {
		return b.k.not("There is no %s in %s.", in.Part, e.Name)
	}
	if in.PartAmount != "" {
		return b.partOfAll(ctx, e, part, in)
	}
	if len(b.all) == 0 {
		return b.k.not("How much of %s was in all of %s?", part.Name, e.Name)
	}
	var err error
	for _, e := range entries {
		had := *b.had(e.Person)
		grams := part.InDish * e.Portion * had.Percent / 100 // of their portion
		if had.Percent == 0 && !had.Nothing() {
			var question *domain.Outcome
			if grams, question = b.k.grams(b.k.draft(part), had.Amount, cmp.Or(had.Unit, "g")); question != nil {
				return *question, nil
			}
		}
		if own, _ := b.k.partOf(e, in.Part); same(own.Grams, grams) { // the usual portion
			continue
		}
		b.but = b.k.with(part.Name, grams)
		var receipt domain.Receipt
		if receipt, err = b.Macros.Correct(ctx, e.ID, domain.EntryChange{Parts: []domain.PartChange{{ID: part.ID, Grams: grams}}}); err != nil {
			break
		}
		b.note(told{lineChanged, receipt.Entries[0], ""}, receipt)
	}
	if err == nil && len(b.told) == 0 {
		for _, e := range entries {
			b.told = append(b.told, told{lineKnown, e.Line(), ""})
		}
	}
	return b.outcome(err)
}

// partOfAll corrects what went into a dish, for everybody who ate of it. A part without an id is something that was forgotten.
func (b *bite) partOfAll(ctx context.Context, e domain.MacroEntry, part domain.DishPart, in domain.CorrectMeal) (domain.Outcome, error) {
	had, ok := domain.ParseHad(in.PartAmount)
	if !ok || had.Percent > 0 {
		return b.k.not("How much of %s was in all of %s?", in.Part, e.Name)
	}
	change, draft := domain.PartAmount{ID: part.ID}, b.k.draft(part)
	if part.ID == 0 {
		if had.Nothing() {
			return did(b.k.l.say("There is no %s in %s.", in.Part, e.Name)), nil
		}
		p, question := b.theProduct(ctx, b.k, in.Part)
		if question != nil {
			return *question, nil
		}
		if p == nil {
			return domain.Outcome{}, fmt.Errorf("%w: neither %s nor the fridge has %s", domain.ErrInvalid, e.Name, in.Part)
		}
		change, draft = domain.PartAmount{ProductID: p.ID}, p.ProductDraft
	}
	if !had.Nothing() {
		grams, question := b.k.grams(draft, had.Amount, cmp.Or(had.Unit, "g"))
		if question != nil {
			return *question, nil
		}
		change.Grams = grams
	}
	receipt, err := b.Macros.CorrectDish(ctx, *e.DishID, domain.DishChange{Parts: []domain.PartAmount{change}})
	if err != nil {
		return domain.Outcome{}, err
	}
	b.but, b.receipts = b.k.with(draft.Name, change.Grams), append(b.receipts, receipt)
	for _, line := range receipt.Entries {
		b.told = append(b.told, told{lineChanged, line, ""})
	}
	return b.outcome(nil)
}

// draft is the product of an ingredient, or only its name when the fridge does not know it.
func (k kitchen) draft(p domain.DishPart) domain.ProductDraft {
	if product := k.productOf(p.ProductID); product != nil {
		return product.ProductDraft
	}
	return domain.ProductDraft{Name: p.Name, DefaultUnit: "g"}
}

// other replaces food that was something else: the same amount of it, unless somebody has said another one.
func (b *bite) other(ctx context.Context, entries []domain.MacroEntry, in domain.CorrectMeal) (domain.Outcome, error) {
	eat := domain.Eat{Food: in.ToFood, Meal: cmp.Or(in.ToMeal, entries[0].Meal), Date: cmp.Or(in.ToDate, entries[0].Date)}
	said := map[string]string{domain.People[0]: in.Person1, domain.People[1]: in.Person2}
	for person, amount := range map[string]*string{domain.People[0]: &eat.Person1, domain.People[1]: &eat.Person2} {
		mine := slices.DeleteFunc(slices.Clone(entries), func(e domain.MacroEntry) bool { return cmp.Or(in.ToPerson, e.Person) != person })
		if len(mine) == 0 {
			continue
		}
		for _, who := range []string{person, mine[0].Person} {
			if *amount == "" && b.had(who) != nil {
				*amount = said[who]
			}
		}
		if *amount == "" {
			if *amount = b.k.together(mine, in.ToFood); *amount == "" {
				return b.k.not("How much of %s did %s have?", in.ToFood, b.k.people([]string{person}))
			}
		}
	}
	outcome, err := b.Eat(ctx, eat)
	if err != nil || !outcome.Done {
		return outcome, err
	}
	for _, e := range entries {
		receipt, err := b.Macros.Remove(ctx, e.ID)
		if err != nil {
			return outcome, err
		}
		b.note(told{lineRemoved, *receipt.Removed, ""}, receipt)
	}
	removed, err := b.outcome(nil)
	return did(removed.Text+" "+outcome.Text, append(outcome.Receipts, removed.Receipts...)...), err
}

// together says how much some entries are, for other food: as people have said it, such as "2 pcs", or in grams when the other food cannot be counted like that.
// It is empty when nobody can add them up.
func (k kitchen) together(entries []domain.MacroEntry, instead string) string {
	sum, grams, unit, alike, weighed := 0.0, 0.0, "", true, true
	for i, e := range entries {
		text, _, _ := strings.Cut(cmp.Or(e.Amount, "100%"), " (") // "2 pcs (120 g)"
		measure := strings.TrimLeft(text, "0123456789.")
		amount, err := strconv.ParseFloat(strings.TrimSuffix(text, measure), 64)
		if err != nil && len(entries) == 1 {
			return text
		}
		alike = alike && err == nil && (i == 0 || measure == unit)
		sum, grams, unit, weighed = sum+amount, grams+e.Eaten, measure, weighed && e.Eaten > 0
	}
	if found := k.find(instead); weighed && len(found) == 1 {
		if p := found[0].product; p == nil { // nobody knows what part of a dish two buns are
			alike = false
		} else if _, known := p.Grams(sum, strings.TrimSpace(unit)); !known {
			alike = false
		}
	}
	switch {
	case alike:
		return number(sum) + unit
	case weighed:
		return number(grams) + " g"
	}
	return ""
}
