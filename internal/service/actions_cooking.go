package service

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// Cook begins, changes and ends the dish that they cook from a recipe.
func (s *Actions) Cook(ctx context.Context, in domain.Cook) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	session, _, err := s.Cooking.Active(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	switch {
	case in.What == "start":
		return s.startCooking(ctx, k, session, in.Recipe)
	case in.What == "next" || in.What == "repeat":
		text, _, err := s.Clock.do(ctx, voiceWish{Kind: map[string]string{"next": voiceNext, "repeat": voiceRepeat}[in.What]}, k.l)
		return domain.Outcome{Done: true, Text: text}, err
	case session == nil && in.What == "finish" && in.Recipe+in.Food != "" && in.Person1+in.Person2 != "": // they have cooked it without the app
		return s.Eat(ctx, domain.Eat{Food: cmp.Or(in.Recipe, in.Food), Meal: in.Meal, Date: in.Date, Person1: in.Person1, Person2: in.Person2})
	case session == nil:
		return domain.Outcome{}, fmt.Errorf("%w: they cook no recipe now. What they have eaten is for eat, and a dish without a recipe for improvise", domain.ErrConflict)
	case in.What == "used":
		return s.used(ctx, k, *session, in)
	case in.What == "abandon":
		if key := fmt.Sprintf("abandon %d", session.ID); in.Confirmed != key {
			question, err := k.not("The timers of %s and what you have used would be gone. Shall I really stop it?", session.RecipeTitle)
			question.Confirm = key
			return question, err
		}
		return did(k.l.say("Stopped: %s.", session.RecipeTitle)), s.Cooking.Finish(ctx, false, nil, "")
	}
	meal, question := k.share(in.Meal, in.Date, session.RecipeTitle, in.Person1, in.Person2)
	if question != nil {
		return *question, nil
	}
	if err := s.Cooking.Finish(ctx, true, meal, in.SaveAs); err != nil {
		return domain.Outcome{}, err
	}
	text := k.l.say("%s is finished.", session.RecipeTitle)
	if in.SaveAs != "" {
		text += " " + k.l.say("It is also saved as %s.", in.SaveAs)
	}
	if meal == nil {
		return did(text + " " + k.l.say("Who has eaten how much of it, and at which meal?")), nil
	}
	eaten, err := s.served(ctx, k, session.RecipeID, *meal, in.Person1, in.Person2)
	return did(text+" "+eaten.Text, eaten.Receipts...), err
}

func (s *Actions) startCooking(ctx context.Context, k kitchen, session *domain.Session, said string) (domain.Outcome, error) {
	recipe, question, err := k.theRecipe(said)
	if question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	if session != nil && session.RecipeID != recipe.ID {
		return k.not("%s is on the stove. Is it finished?", session.RecipeTitle)
	}
	if err := s.Cooking.Start(ctx, recipe.ID); err != nil {
		return domain.Outcome{}, err
	}
	first, _, err := s.Clock.do(ctx, voiceWish{Kind: voiceRepeat}, k.l)
	return did(k.l.say("Let us cook %s.", recipe.Title) + " " + first), err
}

// used changes only the dish, and not its recipe.
func (s *Actions) used(ctx context.Context, k kitchen, session domain.Session, in domain.Cook) (domain.Outcome, error) {
	all := make([]called, len(session.Used))
	for i, u := range session.Used {
		all[i] = k.called(u.Name, u.ProductID)
	}
	found := closest(in.Food, all)
	was, id := domain.Ingredient{Unit: "g"}, int64(0)
	switch len(found) {
	case 0:
	case 1:
		u := session.Used[found[0]]
		was, id = domain.Ingredient{ID: u.ID, Name: u.Name, ProductID: u.ProductID, Amount: u.Grams, Unit: "g"}, u.ID
	default:
		names := make([]string, len(found))
		for i, at := range found {
			names[i] = session.Used[at].Name
		}
		return k.which(names)
	}
	item, question, err := k.ingredient(was, domain.RecipeItem{Name: in.Food, Amount: in.Amount})
	if question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	product := k.productOf(item.ProductID)
	switch {
	case strings.TrimSpace(in.Amount) == "":
		return k.not("How much of %s is in it?", item.Name)
	case id == 0 && product == nil:
		return domain.Outcome{}, fmt.Errorf("%w: neither the dish nor the fridge has %s", domain.ErrNotFound, in.Food)
	case item.Amount == 0 && id == 0:
	case item.Amount == 0:
		err = s.Cooking.RemoveUsed(ctx, id, true)
	default:
		draft := domain.ProductDraft{Name: item.Name, DefaultUnit: "g"}
		if product != nil {
			draft = product.ProductDraft
		}
		grams, question := k.grams(draft, item.Amount, item.Unit)
		if question != nil {
			return *question, nil
		}
		item.Amount, item.Unit = grams, "g"
		if id == 0 {
			err = s.Cooking.Use(ctx, product.ID, grams, "g", true)
		} else {
			err = s.Cooking.CorrectUsed(ctx, id, grams, true)
		}
	}
	return did(k.l.say("This time %s is %s. The recipe stays as it is.", session.RecipeTitle, k.with(item.Name, item.Amount))), err
}

// share reads who has eaten which part of a dish. It is nil when nobody has said that, and asks when only a part of it is known.
func (k kitchen) share(meal, date, title, person1, person2 string) (*domain.MealLog, *domain.Outcome) {
	all, unsaid := readEaters(person1, person2)
	if len(all)+len(unsaid) == 0 {
		return nil, nil
	}
	if len(all) == 1 && len(unsaid) == 0 && all[0].had.Percent != 100 { // the rest can be in the fridge
		unsaid = slices.DeleteFunc(slices.Clone(domain.People), func(person string) bool { return person == all[0].person })
	}
	for _, e := range all {
		if e.had.Percent == 0 && !e.had.Nothing() { // nobody knows what the dish weighs
			unsaid = append(unsaid, e.person)
		}
	}
	if len(unsaid) > 0 {
		question, _ := k.not("What part of all of %s did %s have, in percent?", title, k.people(unsaid))
		return nil, &question
	}
	if meal == "" {
		question, _ := k.not("Was that breakfast, lunch, dinner or a snack?")
		return nil, &question
	}
	first := 100 - all[0].had.Percent
	if all[0].person == domain.People[0] {
		first = all[0].had.Percent
	}
	return &domain.MealLog{Date: cmp.Or(date, k.today), Meal: meal, Percent: int(math.Round(min(100, first)))}, nil
}

// served makes the diary say what each of them had of the dish that was just finished. That gives all of it to somebody, but some of it can be left.
func (s *Actions) served(ctx context.Context, k kitchen, recipe int64, meal domain.MealLog, person1, person2 string) (domain.Outcome, error) {
	day, err := s.Macros.Day(ctx, meal.Date)
	if err != nil {
		return domain.Outcome{}, err
	}
	all, _ := readEaters(person1, person2)
	b := &bite{Actions: s, k: k, all: all}
	day = slices.DeleteFunc(day, func(e domain.MacroEntry) bool {
		return e.Meal != meal.Meal || e.DishID == nil || e.RecipeID == nil || *e.RecipeID != recipe
	})
	if len(day) == 0 {
		return b.outcome(nil)
	}
	dish := *slices.MaxFunc(day, func(x, y domain.MacroEntry) int { return cmp.Compare(x.ID, y.ID) }).DishID // they can cook the same twice
	for _, e := range day {
		if *e.DishID != dish {
			continue
		}
		if had := b.had(e.Person); had != nil && math.Abs(100*e.Portion-had.Percent) > 0.01 {
			receipt, err := domain.Receipt{}, error(nil)
			if had.Nothing() {
				receipt, err = s.Macros.Remove(ctx, e.ID)
			} else {
				receipt, err = s.Macros.Correct(ctx, e.ID, domain.EntryChange{Percent: &had.Percent})
			}
			if err != nil {
				return domain.Outcome{}, err
			}
			if had.Nothing() {
				continue
			}
			b.note(told{lineLogged, receipt.Entries[0], ""}, receipt)
			continue
		}
		b.told = append(b.told, told{lineLogged, e.Line(), ""})
	}
	if len(b.receipts) == 0 { // everything is right already, but the calories can be without something
		receipt, err := s.Macros.Receipt(ctx, dish)
		if err != nil {
			return domain.Outcome{}, err
		}
		b.receipts = append(b.receipts, receipt)
	}
	return b.outcome(nil)
}

// Improvise does something with a dish that has no recipe.
func (s *Actions) Improvise(ctx context.Context, in domain.Improvise) (domain.Outcome, error) {
	k, err := s.look(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	if in.What == "start" {
		i, err := s.Notes.Start(ctx, in.Name)
		if err != nil {
			return domain.Outcome{}, err
		}
		if in.Text != "" {
			err = s.Notes.Note(ctx, i.ID, in.Text)
		}
		return did(k.l.say("Tell me what you do and add, and I write it down.")), err
	}
	all, err := s.Notes.List(ctx)
	if err != nil {
		return domain.Outcome{}, err
	}
	i, question, err := k.improvised(all, in.Name)
	if question != nil || err != nil {
		return *cmp.Or(question, &domain.Outcome{}), err
	}
	switch in.What {
	case "note":
		text := k.l.say("Noted.")
		if i.CookingSince == nil {
			text = k.l.say("Noted for %s.", i.Title)
		}
		return did(text), s.Notes.Note(ctx, i.ID, in.Text)
	case "continue":
		return did(k.l.say("You go on with %s.", i.Title)), s.Notes.Continue(ctx, i.ID)
	case "write":
		return did(k.l.say("The recipe of %s will be on the screen in a minute.", cmp.Or(in.Title, i.Title))), s.Notes.Write(ctx, i.ID, in.Title)
	case "merge":
		other, question, err := k.improvised(all, in.Other)
		if question != nil || err != nil {
			return *cmp.Or(question, &domain.Outcome{}), err
		}
		merged, err := s.Notes.Merge(ctx, i.ID, other.ID)
		return did(k.l.say("%s is one dish now, with everything of %s.", merged.Title, other.Title)), err
	case "split":
		return s.split(ctx, k, i.ID, in)
	}
	meal, question := k.share(in.Meal, in.Date, i.Title, in.Person1, in.Person2)
	if question != nil {
		return *question, nil
	}
	if in.What == "eaten" && meal == nil {
		return k.not("Who has eaten how much of it, and at which meal?")
	}
	after, err := s.Notes.Finish(ctx, i.ID, meal)
	if err != nil {
		return domain.Outcome{}, err
	}
	outcome := did(k.l.say("%s is paused, and you can always go on with it.", i.Title))
	if meal != nil {
		if outcome, err = s.served(ctx, k, after.ID, *meal, in.Person1, in.Person2); err != nil {
			return domain.Outcome{}, err
		}
	}
	if len(after.Questions) > 0 { // only a model knows that nobody weighs the salt
		outcome.Facts = "Nobody has said this yet. Ask for it in one sentence, except for spices and water, and note the answers: " + strings.Join(after.Questions, " ")
	}
	return outcome, nil
}

// improvised returns the improvisation with a name, or the one that they cook now.
func (k kitchen) improvised(all []domain.ImprovisationSummary, name string) (domain.ImprovisationSummary, *domain.Outcome, error) {
	names := make([]called, len(all))
	for i, a := range all {
		names[i] = called{name: a.Title}
	}
	found := closest(name, names)
	switch {
	case len(found) == 1:
		return all[found[0]], nil, nil
	case len(found) > 1:
		titles := make([]string, len(found))
		for i, at := range found {
			titles[i] = all[at].Title
		}
		question, _ := k.which(titles)
		return domain.ImprovisationSummary{}, &question, nil
	case strings.TrimSpace(name) == "" && len(all) > 0 && (all[0].CookingSince != nil || len(all) == 1):
		return all[0], nil, nil
	}
	return domain.ImprovisationSummary{}, nil, fmt.Errorf("%w: there is no improvisation %q. Say which one of the list, or start a new one", domain.ErrNotFound, name)
}

// split makes a dish of its own of some ingredients, and of the notes that are only about these.
func (s *Actions) split(ctx context.Context, k kitchen, id int64, in domain.Improvise) (domain.Outcome, error) {
	i, err := s.Notes.Get(ctx, id)
	if err != nil {
		return domain.Outcome{}, err
	}
	all := make([]called, len(i.Ingredients))
	for at, item := range i.Ingredients {
		all[at] = k.called(item.Name, item.ProductID)
	}
	split := domain.Split{Title: in.Title, RestTitle: in.Rest}
	moved := map[int]bool{}
	for _, said := range in.Part {
		found := closest(said, all)
		if len(found) == 0 {
			return domain.Outcome{}, fmt.Errorf("%w: there is no %s in %s", domain.ErrNotFound, said, i.Title)
		}
		for _, at := range found {
			if !moved[at] {
				moved[at] = true
				split.IngredientIDs = append(split.IngredientIDs, i.Ingredients[at].ID)
			}
		}
	}
	for _, n := range i.Notes {
		words := tokens(n.Text)
		mentions := func(at int) bool {
			return slices.ContainsFunc(tokens(all[at].name+" "+strings.Join(all[at].words, " ")), func(word string) bool { return slices.Contains(words, word) })
		}
		theirs, others := false, false
		for at := range all {
			if mentions(at) {
				theirs, others = theirs || moved[at], others || !moved[at]
			}
		}
		if theirs && !others {
			split.NoteIDs = append(split.NoteIDs, n.ID)
		}
	}
	part, err := s.Notes.Split(ctx, id, split)
	if err != nil {
		return domain.Outcome{}, err
	}
	rest, err := s.Notes.Get(ctx, id)
	return did(k.l.say("%s is a dish of its own now, next to %s.", part.Title, rest.Title)), err
}
