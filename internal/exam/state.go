package exam

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
)

// The areas of the app. What a case does not mention has to stay as it was.
const (
	inDiary    = "diary"
	inFridge   = "fridge"
	inRecipes  = "recipes"
	inList     = "shopping list"
	inTimers   = "timers"
	inTasks    = "tasks"
	inFeedback = "feedback"
	inMessages = "messages"
	inRest     = "the rest of the app"
)

// State is what the app shows.
type State struct {
	Diary    []domain.MacroEntry // of all days
	Fridge   []domain.Product
	Recipes  []domain.Recipe
	List     []domain.ShoppingItem
	Timers   []domain.KitchenTimer
	Tasks    []domain.HomeItem
	Feedback []domain.Feedback
	Messages []string          // to the other person, in Telegram
	Rest     map[string]string // what else can change, by its address
}

// look reads everything that the app shows, through the same endpoints as the screens.
func (k *Kitchen) look() (State, error) {
	var s State
	var days []domain.DayTotal
	k.ask("GET", "/api/macros/totals?from=2026-10-01&to=2027-03-01", nil, &days) // also what was logged on a wrong day
	for i, d := range days {
		if i > 0 && days[i-1].Date == d.Date { // there is one for each person
			continue
		}
		var entries []domain.MacroEntry
		k.ask("GET", "/api/macros/diary?date="+d.Date, nil, &entries)
		s.Diary = append(s.Diary, entries...)
	}
	k.ask("GET", "/api/fridge/products", nil, &s.Fridge)
	var recipes []domain.RecipeSummary
	k.ask("GET", "/api/recipes", nil, &recipes)
	for _, r := range recipes {
		var recipe domain.Recipe
		k.ask("GET", fmt.Sprintf("/api/recipes/%d", r.ID), nil, &recipe)
		s.Recipes = append(s.Recipes, recipe)
	}
	k.ask("GET", "/api/shopping", nil, &s.List)
	var timers struct{ Timers []domain.KitchenTimer }
	k.ask("GET", "/api/timers", nil, &timers)
	s.Timers = timers.Timers
	var home struct{ Tasks, Events []domain.HomeItem }
	k.ask("GET", "/api/home", nil, &home)
	s.Tasks = home.Tasks
	k.ask("GET", "/api/feedback", nil, &s.Feedback)
	s.Messages = k.chat.toOthers()

	var cooking struct{ Session json.RawMessage } // without the time
	k.ask("GET", "/api/cooking/active", nil, &cooking)
	s.Rest = map[string]string{"cooking": string(cooking.Session), "events": fmt.Sprint(home.Events)}
	for _, path := range []string{"/api/household", "/api/settings", "/api/improvisations", "/api/stores", "/api/media", "/api/memories"} {
		var raw json.RawMessage
		k.ask("GET", path, nil, &raw)
		s.Rest[path] = string(raw)
	}
	return s, k.err
}

// lines describes everything in an area, with one line for each thing: what people would miss when it changed without a reason.
func (s State) lines(area string) map[string]string {
	lines := map[string]string{}
	switch area {
	case inDiary:
		for _, e := range s.Diary {
			lines[fmt.Sprint(e.ID)] = fmt.Sprintf("%s: %s", e.Date, eaten(e))
		}
	case inFridge:
		for _, p := range s.Fridge {
			lines[fmt.Sprint(p.ID)] = fmt.Sprintf("%s: %s; %s", p.Name, p.Level(), strings.Join(details(p), ", "))
		}
	case inRecipes:
		for _, r := range s.Recipes {
			var parts, steps []string
			for _, i := range r.Ingredients {
				parts = append(parts, cmp.Or(i.Quantity(), "some")+" "+i.Name)
			}
			for _, step := range r.Steps {
				steps = append(steps, step.Title+" ("+step.Text+")")
			}
			lines[fmt.Sprint(r.ID)] = fmt.Sprintf("%s: for %d, planned %t, favourite %t, locked %t; %s; %s", r.Title, r.Servings, r.IsPlanned, r.IsFavorite, r.IsLocked,
				strings.Join(parts, ", "), strings.Join(steps, ", "))
		}
	case inList:
		for _, i := range s.List {
			lines[fmt.Sprint(i.ID)] = fmt.Sprintf("%s, bought %t", strings.TrimSpace(i.Quantity+" "+i.Name), i.IsBought)
		}
	case inTimers:
		for _, t := range s.Timers {
			lines[fmt.Sprint(t.ID)] = fmt.Sprintf("%s: started %s, ends %v, paused %t", t.Name, t.StartedAt.Format("15:04:05"), t.EndsAt, t.Paused())
		}
	case inTasks:
		for _, t := range s.Tasks {
			lines[fmt.Sprint(t.ID)] = fmt.Sprintf("%s, done %t", t.Title, t.IsCompleted)
		}
	case inFeedback:
		for _, f := range s.Feedback {
			lines[fmt.Sprint(f.ID)] = f.Text
		}
	case inRest:
		return s.Rest
	}
	return lines
}

func eaten(e domain.MacroEntry) string {
	return fmt.Sprintf("%s, %s, %s, %.0f kcal", names[e.Person], e.Meal, strings.TrimSpace(e.Amount+" "+e.Name), e.Kcal)
}

// details are what the app knows about a product, apart from how much there is.
func details(p domain.Product) []string {
	known := []string{p.DefaultUnit, p.Category, fmt.Sprintf("%g kcal, %g g protein, %g g fat, %g g carbs", p.Kcal, p.Protein, p.Fat, p.Carbs)}
	if p.Barcode != "" {
		known = append(known, "barcode "+p.Barcode)
	}
	if p.Package != nil {
		known = append(known, fmt.Sprintf("package of %g", *p.Package))
	}
	if p.Pieces != nil {
		known = append(known, fmt.Sprintf("%g pieces in a package", *p.Pieces))
	}
	if p.GramsPerPiece != nil {
		known = append(known, fmt.Sprintf("piece of %g g", *p.GramsPerPiece))
	}
	return known
}

// changes says what is different now, with "-" before what is gone and "+" before what is new.
func (s State) changes(area string, now State) []string {
	var changes []string
	before, after := s.lines(area), now.lines(area)
	for _, id := range slices.Sorted(maps.Keys(before)) {
		if before[id] != after[id] {
			changes = append(changes, "- "+before[id])
		}
	}
	for _, id := range slices.Sorted(maps.Keys(after)) {
		if before[id] != after[id] {
			changes = append(changes, "+ "+after[id])
		}
	}
	return changes
}

// allChanges are those in every area.
func (s State) allChanges(now State) []string {
	var changes []string
	for _, area := range []string{inDiary, inFridge, inRecipes, inList, inTimers, inTasks, inFeedback, inRest} {
		for _, line := range s.changes(area, now) {
			changes = append(changes, area+" "+line)
		}
	}
	return changes
}
