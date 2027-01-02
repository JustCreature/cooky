package service

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// pastFood is one food of an earlier meal, with what each person had of it.
type pastFood struct {
	called
	product *domain.Product // as long as the fridge has it
	part    bool            // of a dish, such as the patty of a burger
	had     map[string][]domain.MacroEntry
}

// pastMeal is everything that the diary has for one meal. The parts of its dishes come after the dishes.
type pastMeal struct {
	date, meal string
	foods      []pastFood
}

func (m *pastMeal) add(k kitchen, e domain.MacroEntry, part bool) {
	at := slices.IndexFunc(m.foods, func(f pastFood) bool { return f.part == part && sameName(f.name, e.Name) })
	if at < 0 {
		f := pastFood{called: called{name: e.Name}, part: part, had: map[string][]domain.MacroEntry{}}
		if p := slices.IndexFunc(k.products, func(p domain.Product) bool { return e.ProductID != nil && p.ID == *e.ProductID }); p >= 0 {
			f.product = &k.products[p]
			f.words = productCalled(*f.product).words
		}
		at, m.foods = len(m.foods), append(m.foods, f)
	}
	m.foods[at].had[e.Person] = append(m.foods[at].had[e.Person], e)
}

// earlier returns the meals of the last two months, the oldest first.
func (s *Actions) earlier(ctx context.Context, k kitchen) ([]pastMeal, error) {
	entries, err := s.Macros.repo.Since(ctx, k.now.Add(-habitTime).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	var meals []pastMeal
	in := func(e domain.MacroEntry) *pastMeal {
		at := slices.IndexFunc(meals, func(m pastMeal) bool { return m.date == e.Date && m.meal == e.Meal })
		if at < 0 {
			at, meals = len(meals), append(meals, pastMeal{date: e.Date, meal: e.Meal})
		}
		return &meals[at]
	}
	for _, e := range entries {
		in(e).add(k, e, false)
		for _, p := range e.Parts {
			if p.Grams > 0 || p.Kcal > 0 {
				in(e).add(k, domain.MacroEntry{
					Date: e.Date, Person: e.Person, Meal: e.Meal, Name: p.Name, Amount: domain.FormatAmount(p.Grams, "g"), Macros: p.Macros, Origin: p.Origin, ProductID: p.ProductID, Eaten: p.Grams,
				}, true)
			}
		}
	}
	return meals, nil
}

// have returns the places of the foods with these names, and the names that are not there. Two names are never the same food, so "oats and oat milk" need both.
// With the score, the better one of two meals wins: "milk" is rather a glass of milk than the milk in the pancakes, and least of all a milkshake.
func (m pastMeal) have(names []string) (places []int, missing []string, score int) {
	all := make([]called, len(m.foods))
	for i, f := range m.foods {
		all[i] = f.called
	}
	for _, name := range names {
		found, way := likeliest(name, all)
		found = slices.DeleteFunc(found, func(at int) bool { return slices.Contains(places, at) })
		if len(found) == 0 {
			missing = append(missing, name)
			continue
		}
		at := found[0]
		if places, score = append(places, at), score+4; way != partOfWord {
			score += 2
		}
		if !m.foods[at].part {
			score++
		}
	}
	return places, missing, score
}

// newest returns the meal that somebody means, which is the newest one with most of these foods, with their places in it. Without names, every meal fits.
func newest(meals []pastMeal, in domain.CopyEaten, names []string) (then *pastMeal, places []int, missing []string) {
	best := 0
	for i, m := range slices.Backward(meals) {
		if in.ThenMeal != "" && m.meal != in.ThenMeal || in.ThenDate != "" && (m.date < in.ThenDate || m.date > cmp.Or(in.ThenTo, in.ThenDate)) {
			continue
		}
		if len(names) == 0 {
			return &meals[i], nil, nil
		}
		if found, not, score := m.have(names); score > best {
			then, places, missing, best = &meals[i], found, not, score
		}
	}
	return then, places, missing
}

// nearest sorts meals so that the one next to a date comes last, where the newest one is otherwise. Last week is for some models a single day.
func nearest(meals []pastMeal, date string) []pastMeal {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return meals
	}
	away := func(m pastMeal) time.Duration {
		then, _ := time.Parse(time.DateOnly, m.date) // from the diary
		return then.Sub(day).Abs()
	}
	meals = slices.Clone(meals)
	slices.SortStableFunc(meals, func(a, b pastMeal) int { return cmp.Compare(away(b), away(a)) })
	return meals
}

// CopyEaten logs what people had in an earlier meal once more: one food of it, or the whole meal. The app looks for it: models that had to search the diary
// themselves gave up, or forgot a part of it on the way.
func (s *Actions) CopyEaten(ctx context.Context, in domain.CopyEaten) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	if in.Date = cmp.Or(in.Date, k.today); in.Date > k.today {
		return k.not("That day has not come yet, so nothing is in the diary.")
	}
	names := slices.DeleteFunc(in.Foods, func(name string) bool { return len(tokens(name)) == 0 })
	in.Whole = in.Whole || len(names) == 0
	if len(names) == 0 && in.ThenMeal == "" && in.ThenDate == "" { // they have said it, and only the model has left it out
		return domain.Outcome{}, fmt.Errorf("%w: send in foods what they had again, as they have said it, or in then_meal and then_date which meal it was", domain.ErrInvalid)
	}
	meals, err := s.earlier(ctx, k)
	if err != nil {
		return domain.Outcome{}, err
	}
	meals = slices.DeleteFunc(meals, func(m pastMeal) bool { return m.date > in.Date || m.date == in.Date && m.meal == in.Meal }) // the one that they are just telling
	anytime := in
	anytime.ThenDate, anytime.ThenTo, anytime.ThenMeal = "", "", ""
	var c copying
	for first := true; first || len(names) > 0; first = false { // what they had together that day, and then what else they have named
		then, places, missing := newest(meals, in, names)
		if then == nil && len(names) > 0 {
			if then, places, missing = newest(nearest(meals, in.ThenDate), anytime, names); then != nil && in.ThenTo == "" && in.ThenDate >= k.now.AddDate(0, 0, -1).Format(time.DateOnly) { // they know what they had yesterday
				c.asks = k.l.say("There was no %s on that day, and the last time was %s. Shall I take that?", k.l.list(names), k.when(lineLogged, then.line()))
				break
			}
		}
		if then == nil {
			c.unknown = names
			break
		}
		foods := slices.DeleteFunc(slices.Clone(then.foods), func(f pastFood) bool { return f.part })
		if !in.Whole {
			foods = nil
			for _, at := range places {
				foods = append(foods, then.foods[at])
			}
		}
		own := map[string]bool{} // who has had something of a whole meal. "Alex had the same breakfast" does not mean the eggs of Kim
		for _, f := range foods {
			for person, had := range f.had {
				own[person] = own[person] || in.Whole && len(had) > 0
			}
		}
		c.texts = append(c.texts, k.l.say("The same as %s.", k.when(lineLogged, then.line())))
		for _, f := range foods {
			if err := c.add(s.serve(ctx, k, f, in, own)); err != nil {
				return c.outcome(k, err)
			}
		}
		if names = missing; in.Whole && len(missing) > 0 {
			c.texts = append(c.texts, k.l.say("There was no %s in it.", k.l.list(missing)))
			break
		}
	}
	if c.done == 0 && c.asks == "" {
		about := ""
		if len(c.unknown) > 0 {
			about = " with " + english.list(c.unknown)
		}
		return domain.Outcome{}, fmt.Errorf("%w: the diary of the last two months has no such meal%s. When they have said how much it was, log it with eat", domain.ErrNotFound, about)
	}
	return c.outcome(k, nil)
}

func (m pastMeal) line() domain.EatenLine { return domain.EatenLine{Date: m.date, Meal: m.meal} }

// copying is what has come of it so far.
type copying struct {
	texts    []string
	receipts []domain.Receipt
	unknown  []string // foods that are not in the diary
	done     int
	asks     string
}

func (c *copying) add(o domain.Outcome, err error) error {
	if c.receipts = append(c.receipts, o.Receipts...); o.Text != "" {
		c.texts, c.done = append(c.texts, o.Text), c.done+1
	}
	return err
}

// outcome tells what is in the diary now. An error in the middle must not hide that.
func (c *copying) outcome(k kitchen, err error) (domain.Outcome, error) {
	if err != nil {
		why, known := said(err)
		if c.done == 0 || !known {
			return domain.Outcome{}, err
		}
		c.texts = append(c.texts, k.l.say("The rest did not work: %s.", why))
	}
	if len(c.unknown) > 0 {
		c.texts = append(c.texts, k.l.say("%s is not in the diary.", capital(k.l.list(c.unknown))))
	}
	if c.asks != "" {
		c.texts = append(c.texts, c.asks)
	}
	return domain.Outcome{Done: c.done > 0, Text: strings.Join(c.texts, " "), Receipts: c.receipts}, nil
}

// serve logs one food of an earlier meal once more. Whoever did not have it gets what the other one had, unless they had something else then.
func (s *Actions) serve(ctx context.Context, k kitchen, f pastFood, in domain.CopyEaten, own map[string]bool) (domain.Outcome, error) {
	portions := map[string][]domain.MacroEntry{}
	for i, person := range domain.People {
		switch {
		case in.For != "" && in.For != domain.Both && in.For != person:
		case len(f.had[person]) > 0 || in.For == "" || own[person]:
			portions[person] = f.had[person]
		default:
			portions[person] = f.had[domain.People[1-i]]
		}
	}
	all := domain.Outcome{}
	for i := range max(len(portions[domain.People[0]]), len(portions[domain.People[1]])) { // a second portion of that day is one of this day, too
		entries := map[string]domain.MacroEntry{}
		for person, had := range portions {
			if i < len(had) {
				entries[person] = had[i]
			}
		}
		done, err := s.serveOnce(ctx, k, f, entries, domain.Eat{Food: f.name, Meal: in.Meal, Date: in.Date, Again: i > 0})
		all.Text, all.Receipts = strings.TrimSpace(all.Text+" "+done.Text), append(all.Receipts, done.Receipts...)
		if err != nil {
			return all, err
		}
	}
	return all, nil
}

func (s *Actions) serveOnce(ctx context.Context, k kitchen, f pastFood, entries map[string]domain.MacroEntry, in domain.Eat) (domain.Outcome, error) {
	day, err := s.Macros.Day(ctx, in.Date)
	if err != nil {
		return domain.Outcome{}, err
	}
	amounts, recipe := map[string]string{}, int64(0)
	onlyValues := f.part && f.product == nil // only the diary knows what that was
	for person, e := range entries {
		amounts[person] = amountOfEntry(e)
		_, ok := domain.ParseHad(amounts[person])
		if onlyValues = onlyValues || !ok || e.TypedOver != nil || e.DishID != nil && e.RecipeID == nil; e.RecipeID != nil {
			recipe = *e.RecipeID
		}
	}
	in.Person1, in.Person2 = amounts[domain.People[0]], amounts[domain.People[1]]
	eaters, _ := readEaters(in.Person1, in.Person2)
	b := &bite{Actions: s, k: k, day: day, all: eaters, in: in}
	known := slices.IndexFunc(k.recipes, func(r domain.RecipeSummary) bool { return r.ID == recipe })
	var done domain.Outcome
	switch {
	case onlyValues || recipe != 0 && known < 0:
	case known >= 0:
		done, err = b.recipe(ctx, k.recipes[known])
	case f.product != nil:
		done, err = b.product(ctx, *f.product)
	default: // the fridge can have it by now
		done, err = s.Eat(ctx, in)
	}
	if done.Done {
		return done, err
	}
	if err != nil {
		slog.InfoContext(ctx, "an earlier meal is copied with the values of that day", "food", f.name, "err", err)
	}
	return b.copied(ctx, entries)
}

// amountOfEntry is what somebody had, in words that an action understands.
func amountOfEntry(e domain.MacroEntry) string {
	switch {
	case e.DishID != nil:
		return strconv.FormatFloat(100*e.Portion, 'f', -1, 64) + "%"
	case e.Amount == "" && e.Eaten > 0:
		return domain.FormatAmount(e.Eaten, "g")
	}
	return e.Amount
}

// copied logs the values of earlier entries as they are.
func (b *bite) copied(ctx context.Context, entries map[string]domain.MacroEntry) (domain.Outcome, error) {
	var err error
	for _, person := range domain.People {
		then, ok := entries[person]
		if !ok || err != nil {
			continue
		}
		there := b.before(person, func(o domain.MacroEntry) bool { return sameName(o.Name, then.Name) })
		if len(there) > 0 && !b.in.Again {
			b.told = append(b.told, told{lineKnown, there[len(there)-1].Line(), ""})
			continue
		}
		var logged domain.LoggedEntry
		had := then.Given()
		if logged, err = b.Macros.Log(ctx, domain.NewEntry{
			Date: b.in.Date, Person: person, Meal: b.in.Meal, Name: then.Name, Macros: &had, Portion: then.Amount, Source: then.Source, Confidence: then.Confidence,
		}); err == nil {
			b.note(told{lineLogged, logged.Line(), ""}, logged.Receipt)
		}
	}
	return b.outcome(err)
}
