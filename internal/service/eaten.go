package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	mostElsewhere = 25 // foods that the assistant knows by name
	mostEaten     = 20 // entries of the diary in one answer about some food
	mostOfDays    = 80 // and about some days
)

// elsewhere returns what the household had lately that is neither in the fridge nor a recipe, such as a chocolate bar. The newest is the last.
func (s *Macros) elsewhere(ctx context.Context, now time.Time) ([]domain.MacroEntry, error) {
	return s.repo.Elsewhere(ctx, now.Add(-habitTime).Format(time.DateOnly))
}

// Elsewhere returns the names of that food, the newest first, and describes it for the assistant. Otherwise nobody knows that the "Bueno sticks" are the
// "Kinder Bueno" of last week.
func (s *Macros) Elsewhere(ctx context.Context, now time.Time) (text string, names []string, err error) {
	entries, err := s.elsewhere(ctx, now)
	if err != nil {
		return "", nil, err
	}
	var lines []string
	for _, e := range slices.Backward(entries) {
		if len(names) == mostElsewhere {
			break
		}
		if slices.ContainsFunc(names, func(known string) bool { return sameName(known, e.Name) }) {
			continue
		}
		line := "- " + e.Name
		if e.Amount != "" {
			line += ", the last time " + e.Amount
		}
		names, lines = append(names, e.Name), append(lines, line)
	}
	if len(lines) == 0 {
		return "", nil, nil
	}
	return "Food that is not in the fridge, and that they had before. The app still knows its calories, so it needs only this name and how much it was:\n" + strings.Join(lines, "\n"), names, nil
}

// eaten lists what the diary has about some food, for "we had that last week", or everything of some days. A part of the name is enough, because nobody
// remembers how it was written.
func (s *Actions) eaten(ctx context.Context, k kitchen, in domain.LookUp) (string, error) {
	from, most := k.now.Add(-habitTime).Format(time.DateOnly), mostEaten
	said := tokens(in.Name)
	if len(said) == 0 {
		from, most = k.now.AddDate(0, 0, -6).Format(time.DateOnly), mostOfDays
	}
	from = cmp.Or(in.Date, from)
	entries, err := s.Macros.repo.Since(ctx, from)
	if err != nil {
		return "", err
	}
	entries = slices.DeleteFunc(entries, func(e domain.MacroEntry) bool {
		known := strings.Join(tokens(e.Name), " ")
		return in.To != "" && e.Date > in.To || in.Meal != "" && e.Meal != in.Meal || len(said) > 0 &&
			!slices.ContainsFunc(said, func(word string) bool { return len([]rune(word)) > 2 && strings.Contains(known, word) })
	})
	if len(entries) == 0 && len(said) == 0 {
		return "", fmt.Errorf("%w: nothing is in the diary from %s to %s", domain.ErrNotFound, from, cmp.Or(in.To, k.today))
	}
	if len(entries) == 0 {
		return "", fmt.Errorf("%w: the diary has nothing like %q since %s", domain.ErrNotFound, in.Name, from)
	}
	slices.Reverse(entries)
	lines := []string{"What they had, the newest first. copy_eaten logs one of these once more:"}
	for _, e := range entries[:min(len(entries), most)] {
		lines = append(lines, fmt.Sprintf("%s | %s | %s | %s | %s | %s", e.Date, e.Meal, k.names[e.Person], e.Name, cmp.Or(e.Amount, "nobody has said how much"), short(e.Macros)))
	}
	return strings.Join(lines, "\n"), nil
}

// lastTime returns what they had of some food the last time, before the meal that they talk about now, or nil.
func (s *Actions) lastTime(ctx context.Context, k kitchen, in domain.Eat) (map[string][]domain.MacroEntry, error) {
	meals, err := s.earlier(ctx, k)
	if err != nil {
		return nil, err
	}
	for _, m := range slices.Backward(meals) {
		if m.date > in.Date || m.date == in.Date && m.meal == in.Meal {
			continue
		}
		for _, f := range m.foods {
			if len(compared(in.Food, []called{f.called}, true)) > 0 {
				return f.had, nil
			}
		}
	}
	return nil, nil
}

// asBefore replaces "same" with what this person had the last time, or otherwise the other one. Without that, nobody has said how much.
func asBefore(said, person string, before map[string][]domain.MacroEntry) string {
	if !slices.Contains(sameAgain, plainWords(said)) {
		return said
	}
	for _, had := range [][]domain.MacroEntry{before[person], before[domain.People[0]], before[domain.People[1]]} {
		if len(had) > 0 && amountOfEntry(had[0]) != "" {
			return amountOfEntry(had[0])
		}
	}
	return "?"
}

var sameAgain = []string{"same", "the same", "same as last time", "the same as last time", "as last time", "das gleiche", "gleich viel", "wie letztes mal"}

// reminds says how much it was the last time, so that "the same" is a good answer to the question. It is empty when the diary does not know that.
func (k kitchen) reminds(before map[string][]domain.MacroEntry) string {
	var all []string
	for _, person := range domain.People {
		if had := before[person]; len(had) > 0 && amountOfEntry(had[0]) != "" {
			all = append(all, amountOfEntry(had[0]))
		}
	}
	switch {
	case len(all) == 0:
		return ""
	case len(all) == 2 && all[0] == all[1]:
		return k.l.say("The last time, it was %s each.", all[0]) + " "
	}
	return k.l.say("The last time, it was %s.", k.l.list(all)) + " "
}

// known returns the values that the same food had the last time, when people count it in the same way now: four pieces have twice the calories of two. It is nil
// when only an estimate can help.
func (b *bite) known(ctx context.Context) (*domain.FoodValues, error) {
	entries, err := b.Macros.elsewhere(ctx, b.k.now)
	if err != nil {
		return nil, err
	}
	for _, e := range slices.Backward(entries) {
		of, ok := domain.ParseHad(e.Amount)
		if !ok || of.Nothing() || !sameName(e.Name, b.in.Food) {
			continue
		}
		if b.in.Values != nil && e.Date == b.in.Date && e.Meal == b.in.Meal { // these values correct it
			continue
		}
		values := domain.FoodValues{Of: e.Amount, GivenMacros: e.Given(), Source: e.Source, Confidence: e.Confidence}
		grams, weighed := domain.ProductDraft{}.Grams(of.Amount, of.Unit)
		if parts := slices.ContainsFunc(b.all, func(now eater) bool { return now.had.Percent > 0 }); parts && weighed && grams > 0 { // half of the package, and the last time 80 g of it
			values.Of, values.GivenMacros = "100 g", values.Times(100/grams)
			return &values, nil
		}
		if b.in.Shared != "" || slices.ContainsFunc(b.all, func(now eater) bool { return !b.alike(now.had, of) }) {
			continue // "40% of 1250 g" says more
		}
		if of.Percent > 0 {
			values.Of, values.GivenMacros = "1 pcs", values.Times(100/of.Percent)
		}
		return &values, nil
	}
	return nil, nil
}

// alike reports whether two amounts count the same, such as slices.
func (b *bite) alike(now, before domain.Had) bool {
	word := b.measure(before.Word)
	if now.Percent > 0 {
		return before.Percent > 0 || before.Amount == 1 && before.Unit == "pcs" && word == ""
	}
	times, _ := now.Of(before)
	counted := tokens(b.measure(now.Word))
	if len(counted) == 0 && now.Unit == "pcs" && now.Amount > 1 && before.Unit == "pcs" {
		return true // some models write "4 pcs" for four sticks. But "1 pcs" can be a whole pizza, and last time it was a slice
	}
	return before.Percent == 0 && times > 0 && slices.Equal(counted, tokens(word))
}

// measure is the word for what somebody counts, such as "slice", or nothing when that is the food itself: "2 eggs".
func (b *bite) measure(word string) string {
	if said := tokens(word); len(said) == 0 || slices.Contains(tokens(b.in.Food), said[0]) {
		return ""
	}
	return word
}
