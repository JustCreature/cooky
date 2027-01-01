package service

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicMacros is published when the food diary or a goal changes.
const TopicMacros = "macros"

const mostKcal = 4000 // that one person eats at once

// Macros manages the food diary of both people.
type Macros struct {
	repo     *repo.Macros
	products *repo.Products
	recipes  *Recipes
	scanner  *Scanner
	hub      *events.Hub
}

// NewMacros returns a Macros service.
func NewMacros(r *repo.Macros, products *repo.Products, recipes *Recipes, scanner *Scanner, hub *events.Hub) *Macros {
	return &Macros{repo: r, products: products, recipes: recipes, scanner: scanner, hub: hub}
}

// Profiles returns both people with their goals.
func (s *Macros) Profiles(ctx context.Context) ([]domain.Profile, error) { return s.repo.Profiles(ctx) }

// SetName changes the name of a person. An empty one forgets it.
func (s *Macros) SetName(ctx context.Context, person, name string) error {
	name, err := s.CheckName(ctx, person, name)
	if err != nil {
		return err
	}
	return s.profileChanged(s.repo.SetName(ctx, person, name))
}

// CheckName returns a name without needless spaces, or why a person cannot have it. Two people with one name could not be told apart.
func (s *Macros) CheckName(ctx context.Context, person, name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > 40 {
		return "", fmt.Errorf("%w: a name can have up to 40 letters", domain.ErrInvalid)
	}
	people, err := s.repo.Profiles(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range people {
		if p.Person != person && strings.EqualFold(p.DisplayName, name) {
			return "", fmt.Errorf("%w: the other person is already called %s", domain.ErrInvalid, p.DisplayName)
		}
	}
	return name, nil
}

// SetGoals changes the daily goals of a person.
func (s *Macros) SetGoals(ctx context.Context, person string, goals domain.Goals) error {
	goals, err := goals.Settled()
	if err != nil {
		return err
	}
	return s.profileChanged(s.repo.SetGoals(ctx, person, goals))
}

// AskName reports whether to ask a person for their name: when nobody has entered or asked for it.
func (s *Macros) AskName(ctx context.Context, person string) (bool, error) {
	return s.repo.AskName(ctx, person)
}

func (s *Macros) profileChanged(err error) error {
	if err == nil {
		s.hub.Publish(TopicMacros)
	}
	return err
}

// Day returns what the household ate on a day.
func (s *Macros) Day(ctx context.Context, date string) ([]domain.MacroEntry, error) {
	return s.repo.Day(ctx, date)
}

const (
	habitTime  = 60 * 24 * time.Hour
	mostHabits = 20
)

// Habits describes what the household often eats, for the assistant. It is empty when nobody eats anything twice.
func (s *Macros) Habits(ctx context.Context, now time.Time) (string, error) {
	habits, err := s.habits(ctx, now)
	if err != nil || len(habits) == 0 {
		return "", err
	}
	lines := make([]string, len(habits))
	for i, h := range habits {
		lines[i] = fmt.Sprintf("- %s, %d meals, the last time %s", h.Name, h.Times, cmp.Or(h.Amount, "all of it"))
	}
	return "What they often eat. When a word fits several things, they mean the one that they often eat:\n" + strings.Join(lines, "\n"), nil
}

func (s *Macros) habits(ctx context.Context, now time.Time) ([]domain.Habit, error) {
	return s.repo.Habits(ctx, now.Add(-habitTime).Format(time.DateOnly), mostHabits)
}

// Totals returns the sums of each day in a period of at most a year.
func (s *Macros) Totals(ctx context.Context, from, to string) ([]domain.DayTotal, error) {
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, fmt.Errorf("%w: from is not a date", domain.ErrInvalid)
	}
	last, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return nil, fmt.Errorf("%w: to is not a date", domain.ErrInvalid)
	}
	if last.Before(first) || last.Sub(first) > 366*24*time.Hour {
		return nil, fmt.Errorf("%w: ask for at most one year", domain.ErrInvalid)
	}
	return s.repo.Totals(ctx, from, to)
}

// Log adds food to the diary. A product goes out of the fridge, as much as was eaten, and so do the ingredients of a recipe that nobody has cooked in
// the app, once for all who eat it. A package that the fridge does not know yet is there afterwards, with what is left of it, because people may buy
// it again. It returns what is in the diary now, because the app calculates the values of a portion.
func (s *Macros) Log(ctx context.Context, n domain.NewEntry) (domain.LoggedEntry, error) {
	entry := domain.MacroEntry{Date: n.Date, Person: n.Person, Meal: n.Meal}
	if n.ProductID == 0 || n.Packaged() {
		n.Unit = cmp.Or(n.Unit, "g")
	}
	var err error
	switch {
	case n.Packaged():
		if n.ProductID, err = s.fromPackage(ctx, n); err == nil {
			err = s.fromProduct(ctx, &entry, n)
		}
	case n.ProductID != 0:
		err = s.fromProduct(ctx, &entry, n)
	case n.RecipeID != 0:
		return s.fromRecipe(ctx, entry, n)
	default:
		entry.Name = strings.TrimSpace(n.Name)
		if n.Source != "" && n.Source != domain.SourceManual && n.Confidence == nil {
			return domain.LoggedEntry{}, fmt.Errorf("%w: values that nobody typed need a confidence from 0 to 100", domain.ErrInvalid)
		}
		if entry.Name == "" || (n.Macros == nil) == (n.Per100 == nil) {
			return domain.LoggedEntry{}, fmt.Errorf("%w: choose a product or a recipe, or enter a name and calories, either of all of it or per 100 g", domain.ErrInvalid)
		}
		entry.Origin = domain.Origin{Source: n.Source, Confidence: n.Confidence}.Settled()
		switch {
		case n.Per100 != nil:
			err = fromTable(&entry, n)
		case n.Percent != nil:
			entry.Macros, entry.Amount = n.Macros.Macros(n.Source).Times(*n.Percent/100), number(*n.Percent)+"%"
		default:
			entry.Macros, entry.Amount = n.Macros.Macros(n.Source), n.Portion
		}
	}
	if err == nil {
		err = edible(entry.Kcal, entry.Amount, entry.Name)
	}
	if err != nil {
		return domain.LoggedEntry{}, err
	}
	logged, err := s.repo.Add(ctx, entry)
	if s.changed(err) != nil || logged.ProductID == nil {
		return logged, err
	}
	s.scanner.fridge.KeepPhotos(ctx, *logged.ProductID, n.Image, n.Photos)
	if product, err := s.products.Get(ctx, *logged.ProductID); err == nil {
		logged.Left = product.Level()
	}
	return logged, nil
}

// edible refuses what nobody eats at once. A small model has logged 110 eggs instead of 110 g.
func edible(kcal float64, amount, name string) error {
	if kcal <= mostKcal {
		return nil
	}
	return fmt.Errorf("%w: %s of %s would be %.0f kcal for one person. Check the amount and its unit", domain.ErrInvalid, cmp.Or(amount, "all"), name, kcal)
}

func (s *Macros) fromProduct(ctx context.Context, entry *domain.MacroEntry, n domain.NewEntry) error {
	product, err := s.products.Get(ctx, n.ProductID)
	if err != nil {
		return err
	}
	if !product.HasNutrition() {
		return fmt.Errorf("%w: add the nutrition of %s in the fridge first", domain.ErrInvalid, product.Name)
	}
	n.Unit = cmp.Or(n.Unit, product.DefaultUnit) // two eggs, not 2 g of egg
	if entry.Amount, entry.Eaten, err = portionOf(product.ProductDraft, n); err != nil {
		return err
	}
	entry.Name, entry.ProductID = product.Name, &product.ID
	entry.Macros, entry.Origin = product.In(entry.Eaten), product.Origin
	return nil
}

// fromPackage returns the product of the fridge that a package belongs to. It checks the request first, because the fridge remembers the package.
func (s *Macros) fromPackage(ctx context.Context, n domain.NewEntry) (int64, error) {
	amount, err := eaten(domain.NewEntry{Amount: n.Amount}) // by all who share it
	if err != nil {
		return 0, err
	}
	known, err := s.scanner.Known(ctx, n.ProductID, n.Barcode)
	if err != nil {
		return 0, err
	}
	fresh := known == nil || !known.HasNutrition() // otherwise the fridge knows the values already
	if fresh && n.Source == domain.SourceFacts && n.Barcode == "" {
		return 0, fmt.Errorf("%w: values from Open Food Facts need the barcode, too", domain.ErrInvalid)
	}
	seen := domain.ScanResult{Draft: domain.ProductDraft{
		Barcode: n.Barcode, Name: strings.TrimSpace(n.Name), Category: cmp.Or(n.Category, "other"), DefaultUnit: "g",
	}}
	if n.Package > 0 {
		seen.Draft.Package = &n.Package
	}
	if n.Pieces > 0 {
		seen.Draft.Pieces = &n.Pieces
	}
	if n.Unit == "ml" {
		seen.Draft.DefaultUnit = n.Unit
	}
	seen.Draft.SettlePackage(nil)
	grams, ok := seen.Draft.Grams(amount, n.Unit)
	if fresh && !ok {
		return 0, fmt.Errorf("%w: the fridge does not know this package, so the amount must be in g or ml, or whole_package and pieces_per_package have to say what a piece weighs", domain.ErrInvalid)
	}
	if n.Per100 != nil {
		if fresh && n.Source != domain.SourceManual && n.Confidence == nil {
			return 0, fmt.Errorf("%w: values that nobody typed need a confidence from 0 to 100", domain.ErrInvalid)
		}
		seen.Origin = domain.Origin{Source: n.Source, Confidence: n.Confidence}.Settled()
		seen.Draft.Kcal, seen.Draft.Protein, seen.Draft.Fat, seen.Draft.Carbs = n.Per100.Kcal, n.Per100.Protein, n.Per100.Fat, n.Per100.Carbs
		seen.Draft.Fiber, seen.Draft.FiberSource = n.Per100.Fiber, n.Source
	}
	product, err := s.scanner.Package(ctx, known, seen, grams, func(d domain.ProductDraft) error {
		_, _, err := portionOf(d, n)
		return err
	})
	return product.ID, err
}

// portionOf returns how much one person ate of a product, as it was entered and in grams, unless nobody can eat that.
func portionOf(d domain.ProductDraft, n domain.NewEntry) (amount string, grams float64, err error) {
	own, err := eaten(n)
	if err != nil {
		return "", 0, err
	}
	amount, grams, ok := d.Portion(own, n.Unit)
	if !ok {
		return "", 0, unknownUnit(d, n.Unit)
	}
	return amount, grams, edible(d.In(grams).Kcal, amount, d.Name)
}

// unknownUnit says what the fridge has to know before somebody can use pieces or packages of a product.
func unknownUnit(d domain.ProductDraft, unit string) error {
	missing := "the weight of one piece of"
	if unit == "pack" {
		missing = "what one package holds of"
	}
	return fmt.Errorf("%w: enter %s %s in the fridge first", domain.ErrInvalid, missing, d.Name)
}

// fromTable calculates food that is not in the fridge from its values per 100 g.
func fromTable(entry *domain.MacroEntry, n domain.NewEntry) error {
	amount, err := eaten(n)
	if err != nil {
		return err
	}
	grams, ok := domain.ProductDraft{}.Grams(amount, n.Unit)
	if !ok {
		return fmt.Errorf("%w: with values per 100 g, the amount must be in g or ml", domain.ErrInvalid)
	}
	entry.Macros, entry.Amount = n.Per100.Macros(n.Source).Times(grams/100), number(amount)+" "+n.Unit
	return nil
}

// eaten is the part of an amount that one person ate.
func eaten(n domain.NewEntry) (float64, error) {
	if n.Amount <= 0 {
		return 0, fmt.Errorf("%w: how much did you eat?", domain.ErrInvalid)
	}
	if n.Percent == nil {
		return n.Amount, nil
	}
	return n.Amount * *n.Percent / 100, nil
}

func (s *Macros) fromRecipe(ctx context.Context, entry domain.MacroEntry, n domain.NewEntry) (domain.LoggedEntry, error) {
	recipe, err := s.recipes.Estimated(ctx, n.RecipeID)
	if err != nil {
		return domain.LoggedEntry{}, err
	}
	if n.Percent == nil {
		return domain.LoggedEntry{}, fmt.Errorf("%w: how much of the dish did you eat?", domain.ErrInvalid)
	}
	if recipe.IsDraft {
		return domain.LoggedEntry{}, fmt.Errorf("%w: %s is an improvisation. Log it for both people at once, with POST /api/improvisations/%d/finish", domain.ErrInvalid, recipe.Title, recipe.ID)
	}
	products, err := s.products.List(ctx)
	if err != nil {
		return domain.LoggedEntry{}, err
	}
	entry.Name = recipe.Title
	logged, err := s.repo.AddPortion(ctx, entry, recipe, *n.Percent/100, recipe.Parts(products), func(e domain.MacroEntry) error {
		if len(e.Parts) == 0 {
			return fmt.Errorf("%w: nobody has said how much of anything is in %s", domain.ErrInvalid, recipe.Title)
		}
		return edible(e.Kcal, e.Amount, e.Name)
	})
	if err == nil && logged.Dish != nil && logged.Dish.Unplanned {
		s.hub.Publish(TopicRecipes)
	}
	return logged, s.changed(err)
}

// CorrectDish changes what went into a dish, for everybody who ate from it. A recipe stays as it is, but an improvisation is what they have cooked, so
// it changes, too.
func (s *Macros) CorrectDish(ctx context.Context, id int64, c domain.DishChange) (domain.Receipt, error) {
	improvised, parts, err := s.repo.Improvised(ctx, id)
	if err != nil {
		return domain.Receipt{}, err
	}
	if improvised == 0 {
		receipt, err := s.repo.CorrectDish(ctx, id, c)
		return receipt, s.changed(err)
	}
	recipe, err := s.recipes.Get(ctx, improvised)
	if err != nil {
		return domain.Receipt{}, err
	}
	products, err := s.products.List(ctx)
	if err != nil {
		return domain.Receipt{}, err
	}
	ingredients, gone, err := recipe.Corrected(c.Parts, parts, products)
	if err != nil {
		return domain.Receipt{}, err
	}
	if len(gone) > 0 {
		if _, err := s.repo.CorrectDish(ctx, id, domain.DishChange{Parts: gone}); err != nil {
			return domain.Receipt{}, err
		}
	}
	if err := s.changed(s.recipes.Edit(ctx, improvised, domain.RecipeChange{Ingredients: ingredients})); err != nil {
		return domain.Receipt{}, err
	}
	return s.repo.Receipt(ctx, id, products)
}

// Receipt says what the diary has of a dish, and what is missing about it.
func (s *Macros) Receipt(ctx context.Context, dish int64) (domain.Receipt, error) {
	products, err := s.products.List(ctx)
	if err != nil {
		return domain.Receipt{}, err
	}
	return s.repo.Receipt(ctx, dish, products)
}

// Correct changes a diary entry. Whoever types other values knows better than any database. Another portion of the same food
// is as reliable as the first one.
func (s *Macros) Correct(ctx context.Context, id int64, c domain.EntryChange) (domain.Receipt, error) {
	if c.Times != nil && c.Macros != nil {
		return domain.Receipt{}, fmt.Errorf("%w: times changes the portion and macros the values, so send only one of them", domain.ErrInvalid)
	}
	if c.Percent != nil && (c.Times != nil || c.Macros != nil) || c.Parts != nil && c.Macros != nil {
		return domain.Receipt{}, fmt.Errorf("%w: send either the values, or the portion and the parts", domain.ErrInvalid)
	}
	if c.Quantity != nil && (c.Times != nil || c.Amount != nil) {
		return domain.Receipt{}, fmt.Errorf("%w: quantity says how much it was, so leave out times and amount", domain.ErrInvalid)
	}
	var products []domain.Product
	if c.Quantity != nil {
		var err error
		if products, err = s.products.List(ctx); err != nil {
			return domain.Receipt{}, err
		}
	}
	receipt, err := s.repo.Correct(ctx, id, func(entry *domain.MacroEntry) error {
		dish, before := entry.DishID != nil, entry.Kcal
		if (c.Percent != nil || c.Parts != nil) && !dish {
			return fmt.Errorf("%w: %s is not a dish with a portion and parts. Use times or macros", domain.ErrInvalid, entry.Name)
		}
		entry.Date, entry.Person = cmp.Or(c.Date, entry.Date), cmp.Or(c.Person, entry.Person)
		entry.Meal, entry.Name = cmp.Or(c.Meal, entry.Meal), cmp.Or(strings.TrimSpace(c.Name), entry.Name)
		switch {
		case c.Percent != nil:
			entry.ServeAgain(*c.Percent / 100)
		case c.Times != nil && dish:
			if percent := entry.Portion * *c.Times * 100; percent > 100.01 { // rounded, such as three times 33.34%
				return fmt.Errorf("%w: that would be %s%% of %s. If there was more of it, correct the dish", domain.ErrInvalid, number(percent), entry.Name)
			}
			entry.ServeAgain(min(1, entry.Portion**c.Times))
		case c.Quantity != nil:
			if err := weigh(entry, products, *c.Quantity, c.Unit); err != nil {
				return err
			}
		case c.Times != nil:
			entry.Macros, entry.Eaten, entry.Amount = entry.Times(*c.Times), entry.Eaten**c.Times, portion(entry.Amount, *c.Times)
			entry.Portion *= *c.Times // of the dish that it came from
		}
		if err := entry.Eat(c.Parts); err != nil {
			return err
		}
		if c.Amount != nil && !dish {
			entry.Amount = strings.TrimSpace(*c.Amount)
		}
		if c.Macros != nil && entry.Corrected(*c.Macros) != entry.Macros {
			entry.Macros, entry.Origin = entry.Corrected(*c.Macros), domain.From(domain.SourceManual, 100)
			if entry.DishID != nil {
				entry.TypedOver = entry.DishID
			}
			entry.DishID, entry.Parts = nil, nil // its parts do not add up to that
		}
		if entry.Kcal > before { // less than before is always an improvement
			return edible(entry.Kcal, entry.Amount, entry.Name)
		}
		return nil
	})
	return receipt, s.changed(err)
}

// weigh corrects how much of a product somebody ate. The values follow in proportion, so they are as reliable as before.
func weigh(entry *domain.MacroEntry, products []domain.Product, amount float64, unit string) error {
	at := slices.IndexFunc(products, func(p domain.Product) bool { return entry.ProductID != nil && *entry.ProductID == p.ID })
	if at < 0 || entry.Eaten <= 0 {
		return fmt.Errorf("%w: %s is not from the fridge. Use times for another portion", domain.ErrInvalid, entry.Name)
	}
	unit = cmp.Or(unit, products[at].DefaultUnit)
	text, grams, ok := products[at].Portion(amount, unit)
	if !ok {
		return unknownUnit(products[at].ProductDraft, unit)
	}
	entry.Macros, entry.Eaten, entry.Amount = entry.Times(grams/entry.Eaten), grams, text
	return nil
}

var (
	portionPattern = regexp.MustCompile(`^(\d+(?:[.,]\d+)?)(\s*[\p{L}%].*)?$`)
	weightPattern  = regexp.MustCompile(`^( \p{L}+ \()(\d+(?:[.,]\d+)?)( \p{L}+\))$`)
)

// portion multiplies the text of a portion: twice "150 g" is "300 g", twice "2 pcs (120 g)" is "4 pcs (240 g)", and twice "1/3" is "1/3 × 2".
func portion(text string, times float64) string {
	if text == "" {
		return ""
	}
	parts := portionPattern.FindStringSubmatch(text)
	if parts == nil {
		return text + " × " + number(times)
	}
	more := func(amount string) string {
		value, _ := strconv.ParseFloat(strings.Replace(amount, ",", ".", 1), 64) // the patterns allow only numbers
		return number(value * times)
	}
	if weight := weightPattern.FindStringSubmatch(parts[2]); weight != nil {
		parts[2] = weight[1] + more(weight[2]) + weight[3]
	}
	return more(parts[1]) + parts[2]
}

// Remove deletes a diary entry. What it took out of the fridge goes back.
func (s *Macros) Remove(ctx context.Context, id int64) (domain.Receipt, error) {
	receipt, err := s.repo.Delete(ctx, id)
	return receipt, s.changed(err)
}

func (s *Macros) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicMacros)
		s.hub.Publish(TopicFridge) // the food may come from there
	}
	return err
}

// number shows at most two decimals.
func number(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }
