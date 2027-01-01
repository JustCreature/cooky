package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	mostElsewhere = 25 // foods that the assistant knows by name
	mostEaten     = 20 // entries of the diary in one answer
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

// eaten lists what the diary has about some food, for "we had that last week". A part of the name is enough, because nobody remembers how it was written.
func (s *Actions) eaten(ctx context.Context, k kitchen, name string) (string, error) {
	entries, err := s.Macros.repo.Since(ctx, k.now.Add(-habitTime).Format(time.DateOnly))
	if err != nil {
		return "", err
	}
	said := tokens(name)
	entries = slices.DeleteFunc(entries, func(e domain.MacroEntry) bool {
		known := strings.Join(tokens(e.Name), " ")
		return !slices.ContainsFunc(said, func(word string) bool { return len([]rune(word)) > 2 && strings.Contains(known, word) })
	})
	if len(entries) == 0 {
		return "", fmt.Errorf("%w: the diary of the last two months has nothing like %q", domain.ErrNotFound, name)
	}
	slices.Reverse(entries)
	lines := []string{"What they had of it, the newest first:"}
	for _, e := range entries[:min(len(entries), mostEaten)] {
		amount := e.Amount
		if amount == "" {
			amount = "nobody has said how much"
		}
		lines = append(lines, fmt.Sprintf("%s | %s | %s | %s | %s | %s", e.Date, e.Meal, k.names[e.Person], e.Name, amount, short(e.Macros)))
	}
	return strings.Join(lines, "\n"), nil
}

// known returns the values that the same food had the last time, when people count it in the same way now: four pieces have twice the calories of two. It is nil
// when only an estimate can help.
func (b *bite) known(ctx context.Context) (*domain.FoodValues, error) {
	if b.in.Shared != "" {
		return nil, nil // "40% of 1250 g" says more
	}
	entries, err := b.Macros.elsewhere(ctx, b.k.now)
	if err != nil {
		return nil, err
	}
	for _, e := range slices.Backward(entries) {
		of, ok := domain.ParseHad(e.Amount)
		if !ok || of.Nothing() || !sameName(e.Name, b.in.Food) || slices.ContainsFunc(b.all, func(now eater) bool { return !b.alike(now.had, of) }) {
			continue
		}
		values := domain.FoodValues{Of: e.Amount, GivenMacros: e.Given(), Source: e.Source, Confidence: e.Confidence}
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
