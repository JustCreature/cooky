package service

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// What has happened to a diary entry. These are the beginnings of sentences.
const (
	lineLogged  = "Logged %s: %s."
	lineChanged = "Changed %s: %s."
	lineKnown   = "Already in the diary %s: %s."
	lineRemoved = "Removed %s: %s."
)

// told is a diary entry that people should hear about.
type told struct {
	what string
	line domain.EatenLine
	was  string // its amount before
}

// people are their names, such as "Alex and Kim".
func (k kitchen) people(persons []string) string {
	names := make([]string, len(persons))
	for i, person := range persons {
		names[i] = k.names[person]
	}
	return strings.Join(names, k.l.say(" and "))
}

// tell says what is in the diary now, with the numbers of the app. "But" is what is different about a dish.
func (k kitchen) tell(all []told, but string, receipts []domain.Receipt) string {
	var sentences []string
	for _, what := range []string{lineRemoved, lineLogged, lineChanged, lineKnown} {
		group := slices.DeleteFunc(slices.Clone(all), func(t told) bool { return t.what != what })
		if len(group) > 0 {
			first := group[0].line
			sentences = append(sentences, k.l.say(what, k.when(what, first), strings.TrimSpace(first.Name+" "+but)+", "+k.eaten(group)))
		}
	}
	if names := returned(receipts); len(names) > 0 && slices.ContainsFunc(all, func(t told) bool { return t.what == lineRemoved }) {
		sentences = append(sentences, k.l.say("It is back in the fridge."))
	}
	return strings.Join(append(sentences, k.missing(receipts)...), " ")
}

// returned are the products that the fridge has got back.
func returned(receipts []domain.Receipt) (names []string) {
	for _, r := range receipts {
		for _, move := range r.Fridge {
			if move.Returned != "" && !slices.Contains(names, move.Name) {
				names = append(names, move.Name)
			}
		}
	}
	return names
}

// when says to which meal something belongs.
func (k kitchen) when(what string, line domain.EatenLine) string {
	format := map[string]string{"breakfast": "for breakfast", "lunch": "for lunch", "dinner": "for dinner", "snack": "as a snack"}
	if what == lineRemoved {
		format = map[string]string{"breakfast": "from breakfast", "lunch": "from lunch", "dinner": "from dinner", "snack": "from the snacks"}
	}
	when := k.l.say(format[line.Meal])
	switch line.Date {
	case k.today:
	case k.now.AddDate(0, 0, -1).Format(time.DateOnly):
		when += k.l.say(" yesterday")
	default:
		when += k.l.say(" on %s", line.Date)
	}
	return when
}

// eaten says who had how much: "100 g each for Alex and Kim, 62 kcal each".
func (k kitchen) eaten(group []told) string {
	first := group[0]
	sames := len(group) == 2 && first.line.Amount == group[1].line.Amount && same(first.line.Kcal, group[1].line.Kcal) && first.was == group[1].was
	var each []string
	for _, t := range group {
		who, amount := k.names[t.line.Person], t.line.Amount
		var text string
		switch {
		case sames && t.what == lineRemoved:
			text = k.l.say("%s each for %s", amount, k.people(domain.People))
		case sames && amount == "":
			text = k.l.say("for %s, %.0f kcal each", k.people(domain.People), t.line.Kcal)
		case sames:
			text = k.l.say("%s each for %s, %.0f kcal each", amount, k.people(domain.People), t.line.Kcal)
		case t.what == lineRemoved:
			text = strings.TrimSpace(amount + " " + k.l.say("for %s", who))
		default:
			text = strings.TrimSpace(amount+" "+k.l.say("for %s", who)) + fmt.Sprintf(", %.0f kcal", t.line.Kcal)
		}
		if t.was != "" && t.was != amount {
			text += k.l.say(", instead of %s", t.was)
		}
		if each = append(each, text); sames {
			break
		}
	}
	return strings.Join(each, k.l.say(", and "))
}

// missing says what the calories do not include, and what else has changed.
func (k kitchen) missing(receipts []domain.Receipt) []string {
	var unweighed, unknown, sentences []string
	unplanned := false
	for _, r := range receipts {
		for _, m := range r.Missing {
			list := &unknown
			if m.Reason == domain.MissingWeight {
				list = &unweighed
			}
			if !slices.Contains(*list, m.Name) {
				*list = append(*list, m.Name)
			}
		}
		unplanned = unplanned || r.Dish != nil && r.Dish.Unplanned
	}
	if len(unknown) > 0 {
		sentences = append(sentences, k.l.say("That is without %s, because nobody knows the calories.", k.l.list(unknown)))
	}
	if len(unweighed) > 0 {
		sentences = append(sentences, k.l.say("That is without %s, because nobody knows what one piece weighs.", k.l.list(unweighed)))
	}
	if unplanned {
		sentences = append(sentences, k.l.say("It is not planned any more."))
	}
	return sentences
}

// list joins names as people say them: "butter, eggs and milk".
func (l language) list(names []string) string {
	last := max(0, len(names)-2)
	return strings.Join(append(slices.Clone(names[:last]), strings.Join(names[last:], l.say(" and "))), ", ")
}

// with says how much of an ingredient is in a dish now.
func (k kitchen) with(part string, grams float64) string {
	if grams == 0 {
		return k.l.say("without %s", part)
	}
	return k.l.say("with %s of %s", domain.FormatAmount(grams, "g"), part)
}

// level translates the stock of a product, such as "low, 100 g".
func (l language) level(level string) string {
	status, amount, known := strings.Cut(level, ", ")
	if !known {
		return l.say(status)
	}
	return l.say(status) + ", " + amount
}
