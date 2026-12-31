package service

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// mostRecipes are described with their ingredients. Of all others, only the names are there.
const mostRecipes = 40

// State describes what the app shows now, in short lines. Everything that people talk about has a name here, and that is all a model needs for the actions.
func (s *Actions) State(ctx context.Context) (string, error) {
	k, err := s.look(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Fridge: name = what it is | how much there is | sizes | 100 g or ml have kcal, protein P, fat F, carbs C\n")
	for _, p := range k.products {
		b.WriteString(k.productLine(p) + "\n")
	}
	list, err := s.Fridge.stillNeeded(ctx)
	if err != nil {
		return "", err
	}
	var needed []string
	for _, i := range list {
		needed = append(needed, strings.TrimSpace(i.Quantity+" "+i.Name))
	}
	fmt.Fprintf(&b, "\nShopping list: %s\n\nRecipes:\n", cmp.Or(strings.Join(needed, "; "), "empty"))
	for i, r := range k.recipes {
		if i >= mostRecipes {
			b.WriteString(r.Title + "\n")
			continue
		}
		recipe, err := s.Recipes.repo.Get(ctx, r.ID)
		if err != nil {
			return "", err
		}
		recipe.Calculate(k.products)
		b.WriteString(k.recipeLine(recipe) + "\n")
	}
	if err := s.onStove(ctx, k, &b); err != nil {
		return "", err
	}
	if err := s.homeLines(ctx, &b); err != nil {
		return "", err
	}
	for _, date := range []string{k.now.AddDate(0, 0, -1).Format(time.DateOnly), k.today} { // people correct, and repeat, what they ate yesterday
		day, err := s.day(ctx, k, date)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + day)
	}
	return b.String(), nil
}

func (k kitchen) productLine(p domain.Product) string {
	parts := []string{p.Name, p.Level()}
	if p.Info != "" {
		parts[0] += " = " + p.Info
	}
	var sizes []string
	if p.GramsPerPiece != nil {
		sizes = append(sizes, "1 pcs "+domain.FormatAmount(*p.GramsPerPiece, "g"))
	}
	if p.Package != nil {
		sizes = append(sizes, "1 pack "+domain.FormatAmount(*p.Package, p.DefaultUnit))
	}
	parts = append(parts, strings.Join(sizes, ", "))
	if p.HasNutrition() {
		parts = append(parts, short(domain.Macros{Kcal: p.Kcal, Protein: p.Protein, Fat: p.Fat, Carbs: p.Carbs}))
	}
	return strings.Join(parts, " | ")
}

// short is an amount of energy and nutrients.
func short(m domain.Macros) string {
	return fmt.Sprintf("%.0f kcal %s P %s F %s C", m.Kcal, number(domain.Tenths(m.Protein)), number(domain.Tenths(m.Fat)), number(domain.Tenths(m.Carbs)))
}

// details are everything about a product.
func (k kitchen) details(p domain.Product) string {
	text := fmt.Sprintf("%s | category %s | values from %s", k.productLine(p), p.Category, p.Source)
	if p.Confidence != nil {
		text += fmt.Sprintf(", %d%% sure", *p.Confidence)
	}
	if p.Fiber != nil {
		text += fmt.Sprintf(" | fiber %s g, from %s", number(*p.Fiber), p.FiberSource)
	}
	if p.Barcode != "" {
		text += " | barcode " + p.Barcode
	}
	return text
}

func (k kitchen) recipeLine(r domain.Recipe) string {
	var parts, absent, unknown []string
	for _, i := range r.Ingredients {
		parts = append(parts, strings.TrimSpace(i.Name+" "+i.Quantity()))
		if need := missing(k.products, i); need != nil && i.Amount > 0 {
			absent = append(absent, strings.TrimSpace(i.Name+" "+need.Quantity))
		}
	}
	for _, m := range r.Nutrition.Missing {
		unknown = append(unknown, m.Name)
	}
	line := fmt.Sprintf("%s (id %d) | %d servings, %d min | %s | all of it: %s", r.Title, r.ID, r.Servings, r.EstTotalSec/60, strings.Join(parts, ", "), short(r.Nutrition.Macros))
	if len(unknown) > 0 {
		line += ", without the unknown calories of " + strings.Join(unknown, ", ")
	}
	if len(absent) > 0 {
		line += " | not at home: " + strings.Join(absent, ", ")
	}
	for _, mark := range []struct {
		is   bool
		text string
	}{{r.IsPlanned, "planned"}, {r.IsFavorite, "favourite"}, {r.IsLocked, "locked: only people can open the lock, on the screen"}} {
		if mark.is {
			line += " | " + mark.text
		}
	}
	return line
}

// onStove describes what is being cooked: a recipe, or something that they improvise.
func (s *Actions) onStove(ctx context.Context, k kitchen, b *strings.Builder) error {
	session, now, err := s.Cooking.Active(ctx)
	if err != nil {
		return err
	}
	if session != nil {
		fmt.Fprintf(b, "\nThey cook %s now. Steps:\n", session.RecipeTitle)
		for _, t := range session.Timers {
			fmt.Fprintf(b, "%d. %s: %s", t.StepNum, t.Label, t.Status)
			if t.Status == domain.TimerRunning || t.Status == domain.TimerPaused {
				b.WriteString(", " + english.timeLeft(t.Remaining(now)))
			}
			b.WriteString("\n")
		}
		var used []string
		for _, u := range session.Used {
			used = append(used, fmt.Sprintf("%s %s", u.Name, domain.FormatAmount(u.Grams, "g")))
		}
		b.WriteString("In the dish: " + strings.Join(used, ", ") + "\n")
	}
	all, err := s.Notes.List(ctx)
	if err != nil || len(all) == 0 {
		return err
	}
	b.WriteString("\nImprovisations, dishes without a recipe:\n")
	for n, i := range all {
		state := "paused"
		if i.CookingSince != nil {
			state = "they cook it now"
		}
		fmt.Fprintf(b, "%s (id %d) | %s", i.Title, i.ID, state)
		if n < 5 { // people correct the last ones
			full, err := s.Notes.Get(ctx, i.ID)
			if err != nil {
				return err
			}
			var parts []string
			for _, item := range full.Ingredients {
				parts = append(parts, strings.TrimSpace(item.Name+" "+cmp.Or(item.Quantity(), "(nobody knows how much)")))
			}
			fmt.Fprintf(b, " | %s | %s", strings.Join(parts, ", "), short(full.Nutrition.Macros))
			for _, e := range full.Eaten {
				fmt.Fprintf(b, " | %s %s%%", k.names[e.Person], number(e.Percent))
			}
		}
		b.WriteString("\n")
	}
	return nil
}

func (s *Actions) homeLines(ctx context.Context, b *strings.Builder) error {
	events, tasks, err := s.Home.Today(ctx)
	if err != nil {
		return err
	}
	b.WriteString("\nTasks:")
	for _, t := range tasks {
		if !t.IsCompleted {
			b.WriteString(" " + t.Title + ";")
		}
	}
	b.WriteString("\nCalendar of today:")
	for _, e := range events {
		at := "all day"
		if !e.AllDay && e.DueAt != nil {
			at = e.DueAt.In(s.Zone).Format("15:04")
		}
		b.WriteString(" " + at + " " + e.Title + ";")
	}
	timers, now, err := s.Timers.List(ctx)
	if err != nil {
		return err
	}
	b.WriteString("\nTimers:")
	for _, t := range timers {
		b.WriteString(" " + t.Name + " " + english.counted(t, now))
		if t.Paused() {
			b.WriteString(", does not run")
		}
		b.WriteString(";")
	}
	if w, err := s.Ambient.Weather(ctx); err == nil {
		fmt.Fprintf(b, "\nWeather: %.0f degrees, %s", w.TemperatureC, w.Condition)
	} else {
		slog.DebugContext(ctx, "the assistant does not know the weather", "err", err)
	}
	b.WriteString("\n")
	return nil
}

// day is the diary of a day, with the sums that people ask for.
func (s *Actions) day(ctx context.Context, k kitchen, date string) (string, error) {
	entries, err := s.Macros.Day(ctx, date)
	if err != nil {
		return "", err
	}
	people, err := s.Macros.Profiles(ctx)
	if err != nil {
		return "", err
	}
	name := date
	if day, err := time.Parse(time.DateOnly, date); err == nil {
		name = day.Format("Monday, 2006-01-02")
	}
	switch date {
	case k.today:
		name = "today, " + name
	case k.now.AddDate(0, 0, -1).Format(time.DateOnly):
		name = "yesterday, " + name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Diary of %s:\n", name)
	told := map[int64]bool{}
	for _, e := range entries {
		fmt.Fprintf(&b, "%s | %s | %s | %s | %s", e.Meal, k.names[e.Person], e.Name, cmp.Or(e.Amount, "all"), short(e.Macros))
		if e.DishID != nil {
			b.WriteString(k.dishParts(e, told[*e.DishID]))
			told[*e.DishID] = true
		}
		b.WriteString("\n")
	}
	if len(entries) == 0 {
		b.WriteString("nothing yet\n")
	}
	for _, p := range people {
		var sum domain.Macros
		for _, e := range entries {
			if e.Person == p.Person {
				sum = sum.Plus(e.Macros)
			}
		}
		fmt.Fprintf(&b, "%s in all: %s, fiber %s g", p.DisplayName, short(sum), number(domain.Tenths(sum.Fiber)))
		if sum.FiberUnknown > 0 {
			b.WriteString(" or more")
		}
		if p.Goals.Kcal > 0 {
			fmt.Fprintf(&b, "; the goal is %.0f kcal, so %.0f are left", p.Goals.Kcal, p.Goals.Kcal-sum.Kcal)
		}
		if p.Goals.By == domain.GoalMacros {
			fmt.Fprintf(&b, ", and %s P %s F %s C", number(p.Goals.Protein), number(p.Goals.Fat), number(p.Goals.Carbs))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// dishParts are the ingredients of a dish. Of those that two people have eaten from, the second one only has what is different.
func (k kitchen) dishParts(e domain.MacroEntry, again bool) string {
	var parts, own, unknown []string
	for _, p := range e.Parts {
		amount := domain.FormatAmount(p.InDish, "g")
		if p.InDish == 0 {
			amount = p.Amount
		}
		parts = append(parts, p.Name+" "+amount)
		if p.Own {
			own = append(own, domain.FormatAmount(p.Grams, "g")+" "+p.Name)
		}
		if p.Missing != "" {
			unknown = append(unknown, p.Name)
		}
	}
	text := ""
	if !again {
		text += " | all of the dish: " + strings.Join(parts, ", ")
	}
	if len(unknown) > 0 {
		text += " | not in the calories, because nobody knows them: " + strings.Join(unknown, ", ")
	}
	if len(own) > 0 {
		text += " | of these only " + strings.Join(own, ", ")
	}
	return text
}

// days are the sums of each day.
func (s *Actions) days(ctx context.Context, k kitchen, from, to string) (string, error) {
	totals, err := s.Macros.Totals(ctx, from, to)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Sums from %s to %s. Days without anything are missing:\n", from, to)
	for _, person := range slices.Sorted(slices.Values(domain.People)) {
		var sum domain.Macros
		count := 0
		for _, t := range totals {
			if t.Person == person {
				fmt.Fprintf(&b, "%s | %s | %s\n", t.Date, k.names[person], short(t.Macros))
				sum, count = sum.Plus(t.Macros), count+1
			}
		}
		if count > 0 {
			fmt.Fprintf(&b, "On average, %s had %s on %d days\n", k.names[person], short(sum.Times(1/float64(count))), count)
		}
	}
	return b.String(), nil
}

// about returns the addresses of what somebody means with a name in an area of the app, or what they do there now.
func (s *Actions) about(ctx context.Context, area, name string) []string {
	k, err := s.look(ctx)
	if err != nil {
		return nil
	}
	var paths []string
	switch area {
	case "recipes":
		all := make([]called, len(k.recipes))
		for i, r := range k.recipes {
			all[i] = called{name: r.Title}
		}
		for _, at := range closest(name, all) {
			paths = append(paths, fmt.Sprintf("/api/recipes/%d", k.recipes[at].ID))
		}
	case "cooking":
		if session, _, err := s.Cooking.Active(ctx); err == nil && session != nil {
			paths = append(paths, fmt.Sprintf("/api/recipes/%d", session.RecipeID))
		}
	case "improvisations":
		improvised, err := s.Notes.List(ctx)
		if err != nil {
			return nil
		}
		all := make([]called, len(improvised))
		for i, n := range improvised {
			all[i] = called{name: n.Title}
		}
		found := closest(name, all)
		if len(found) == 0 && len(improvised) > 0 {
			found = []int{0}
		}
		for _, at := range found {
			paths = append(paths, fmt.Sprintf("/api/improvisations/%d", improvised[at].ID))
		}
	}
	return paths[:min(len(paths), 3)]
}
