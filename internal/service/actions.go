package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// ActionServices are what the actions need.
type ActionServices struct {
	Macros    *Macros
	Fridge    *Fridge
	Recipes   *Recipes
	Notes     *Improviser
	Cooking   *Cooking
	Timers    *Timers
	Clock     *Timekeeper
	Home      *Home
	Ambient   *Ambient
	Feedback  *Feedback
	Scanner   *Scanner
	Estimates *Estimator
	Matcher   *Matcher
	Assistant *Assistant
	Settings  *Settings
	Zone      *time.Location
	Now       func() time.Time

	Write func(ctx context.Context, person, text string) error // in Telegram. Nil without a bot, which comes after the actions
}

// Actions does what the assistant wants: a few complete things, such as logging a meal for both people. A model only says what somebody wants, in the words
// of that person. What they mean with a name, how to calculate, and whether something is missing is decided here.
type Actions struct{ ActionServices }

// NewActions returns an Actions service.
func NewActions(s ActionServices) *Actions { return &Actions{s} }

// sorry is for a request that was only done in part.
func (s *Actions) sorry(ctx context.Context) string {
	settings, err := s.Settings.Get(ctx)
	if err != nil {
		return ""
	}
	return replyLanguage(settings.Language).say("Something went wrong with the rest, please say that again.")
}

// kitchen is what an action has to know to understand names and to answer.
type kitchen struct {
	products []domain.Product
	recipes  []domain.RecipeSummary
	habits   []domain.Habit
	names    map[string]string // of the people
	today    string
	now      time.Time
	l        language
}

func (s *Actions) look(ctx context.Context) (kitchen, error) {
	now := s.Now().In(s.Zone)
	k := kitchen{now: now, today: now.Format(time.DateOnly), names: map[string]string{}}
	settings, err := s.Settings.Get(ctx)
	if err != nil {
		return k, err
	}
	k.l = replyLanguage(settings.Language)
	if k.products, err = s.Fridge.Products(ctx); err != nil {
		return k, err
	}
	if k.recipes, err = s.Recipes.List(ctx); err != nil {
		return k, err
	}
	if k.habits, err = s.Macros.habits(ctx, now); err != nil {
		return k, err
	}
	people, err := s.Macros.Profiles(ctx)
	for _, p := range people {
		k.names[p.Person] = p.DisplayName
	}
	return k, err
}

// did says that something has happened.
func did(text string, receipts ...domain.Receipt) domain.Outcome {
	return domain.Outcome{Done: true, Text: text, Receipts: receipts}
}

// not says why nothing has happened: a question, or something that the app cannot do.
func (k kitchen) not(format string, args ...any) (domain.Outcome, error) {
	return domain.Outcome{Text: k.l.say(format, args...)}, nil
}

// which asks what somebody means.
func (k kitchen) which(names []string) (domain.Outcome, error) {
	return k.not("Which one do you mean: %s?", strings.Join(names, k.l.say(" or ")))
}

// called is something with a name, and the other words that people use for it.
type called struct {
	name  string
	words []string
}

func productCalled(p domain.Product) called {
	return called{p.Name, append(strings.Split(p.Info, ","), p.OtherNames...)}
}

var needless = []string{"the", "a", "an", "of", "some", "our", "my", "der", "die", "das", "den", "dem", "von", "ein", "eine", "einen"}

// tokens are the words of a text without their endings, so that "eggs" are an "egg".
func tokens(text string) []string {
	var all []string
	for _, word := range strings.Fields(plainWords(text)) {
		if slices.Contains(needless, word) {
			continue
		}
		if len([]rune(word)) > 3 {
			word = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(word, "s"), "n"), "e")
		}
		all = append(all, word)
	}
	return all
}

// spelled is a name for a list, as somebody has said it. Only when they mean a product and its name is just misspelled, it is the one of the product.
func spelled(said string, p *domain.Product) string {
	if said = strings.TrimSpace(said); p != nil && domain.Misspelled(p.Name, said) {
		return p.Name
	}
	return capital(said)
}

// closest returns the places of what somebody can mean with a name. The first way to compare them that finds anything counts, so "Milk" is not the "Oat milk".
func closest(said string, all []called) []int { return compared(said, all, false) }

// compared is closest, or only what has the same name. What people talk about is usually there, but what they buy can be new: "bread" became the
// wraps, because these are a "protein bread".
func compared(said string, all []called, strict bool) []int {
	found, way := likeliest(said, all)
	if strict && way >= partOfName {
		return nil
	}
	return found
}

// From here on, a part of the name is enough, and then even a part of a word.
const (
	partOfName = 6
	partOfWord = 7
)

// likeliest also says in which way they fit. The first ones are the surest.
func likeliest(said string, all []called) (found []int, way int) {
	words := tokens(said)
	if len(words) == 0 {
		return nil, 0
	}
	every := func(words []string, fits func(string) bool) bool {
		return len(words) > 0 && !slices.ContainsFunc(words, func(word string) bool { return !fits(word) })
	}
	for way, fits := range []func(called) bool{
		func(c called) bool { return sameName(c.name, said) },
		func(c called) bool { return domain.Fulfils(c.name, said) },
		func(c called) bool {
			return slices.ContainsFunc(c.words, func(word string) bool { return sameName(word, said) })
		},
		func(c called) bool { // some models write what it is behind the name, as they read it
			rest, found := strings.CutPrefix(nameKey(said), nameKey(c.name)+" ")
			return found && strings.ContainsAny(rest[:1], "(=|")
		},
		func(c called) bool { return slices.Equal(tokens(c.name), words) },
		func(c called) bool {
			return domain.Misspelled(c.name, said) || slices.ContainsFunc(c.words, func(word string) bool { return domain.Misspelled(word, said) })
		},
		func(c called) bool {
			known := tokens(c.name + " " + strings.Join(c.words, " "))
			return every(words, func(word string) bool { return slices.Contains(known, word) })
		},
		func(c called) bool { // "Kuchen" is a part of "Zitronenkuchen"
			known := strings.Join(tokens(c.name+" "+strings.Join(c.words, " ")), " ")
			return every(words, func(word string) bool { return len([]rune(word)) > 3 && strings.Contains(known, word) })
		},
		func(c called) bool { // somebody has said more than the name
			return every(tokens(c.name), func(word string) bool { return slices.Contains(words, word) })
		},
	} {
		for i, c := range all {
			if fits(c) {
				found = append(found, i)
			}
		}
		if len(found) > 0 {
			return found, way
		}
	}
	return nil, 0
}

// food is a product or a recipe.
type food struct {
	product *domain.Product
	recipe  *domain.RecipeSummary
}

func (f food) name() string {
	if f.recipe != nil {
		return f.recipe.Title
	}
	return f.product.Name
}

// find returns the products and recipes that somebody can mean with a name. When several fit, it is the one that they often eat.
func (k kitchen) find(said string) []food {
	var all []called
	for _, p := range k.products {
		all = append(all, productCalled(p))
	}
	for _, r := range k.recipes {
		all = append(all, called{name: r.Title})
	}
	var found, usual []food
	for _, at := range closest(said, all) {
		f := food{}
		if at < len(k.products) {
			f.product = &k.products[at]
		} else {
			f.recipe = &k.recipes[at-len(k.products)]
		}
		found = append(found, f)
		if slices.ContainsFunc(k.habits, func(h domain.Habit) bool { return sameName(h.Name, f.name()) }) {
			usual = append(usual, f)
		}
	}
	if len(usual) == 1 {
		return usual
	}
	return found
}

// findProducts is find without the recipes.
func (k kitchen) findProducts(said string) []domain.Product {
	k.recipes = nil
	var found []domain.Product
	for _, f := range k.find(said) {
		found = append(found, *f.product)
	}
	return found
}

func namesOf(found []food) []string {
	names := make([]string, len(found))
	for i, f := range found {
		names[i] = f.name()
	}
	return names
}

// recognise asks Gemini which product somebody means with a word that nobody has used before, or returns nil.
func (s *Actions) recognise(ctx context.Context, k kitchen, said string) *domain.Product {
	quick, cancel := context.WithTimeout(ctx, matchTime)
	defer cancel()
	matches, err := s.Matcher.match(quick, []purchase{{name: said}}, k.products, nil)
	if err != nil {
		slog.WarnContext(ctx, "a name was not compared with the fridge", "err", err)
	}
	return matches[0].product
}

// sameProducts are the products that are called like that, and not only something similar.
func (k kitchen) sameProducts(said string) (same []domain.Product) {
	all := make([]called, len(k.products))
	for i, p := range k.products {
		all[i] = productCalled(p)
	}
	for _, at := range compared(said, all, true) {
		same = append(same, k.products[at])
	}
	return same
}

// bought returns the product that somebody has bought again, or nil when it is new.
func (s *Actions) bought(ctx context.Context, k kitchen, said string) *domain.Product {
	if found := k.sameProducts(said); len(found) == 1 {
		return &found[0]
	}
	quick, cancel := context.WithTimeout(ctx, matchTime)
	defer cancel()
	matches, err := s.Matcher.match(quick, []purchase{{name: said}}, k.products, nil)
	if err != nil { // then something similar is better than the same milk twice
		slog.WarnContext(ctx, "a purchase was not compared with the fridge", "err", err)
		if similar := k.findProducts(said); len(similar) == 1 {
			return &similar[0]
		}
	}
	return matches[0].product
}

// theProduct returns the product that somebody means. The outcome is set when the app has to ask, and both are nil when there is no such product.
func (s *Actions) theProduct(ctx context.Context, k kitchen, said string) (*domain.Product, *domain.Outcome) {
	found := k.findProducts(said)
	if len(found) > 1 {
		names := make([]string, len(found))
		for i, p := range found {
			names[i] = p.Name
		}
		question, _ := k.which(names)
		return nil, &question
	}
	if len(found) == 1 {
		return &found[0], nil
	}
	return s.recognise(ctx, k, said), nil
}

// grams of a product that somebody has. The outcome asks for what is missing to calculate them.
func (k kitchen) grams(d domain.ProductDraft, amount float64, unit string) (float64, *domain.Outcome) {
	grams, ok := d.Grams(amount, unit)
	if ok {
		return grams, nil
	}
	format := "How many grams does one piece of %s weigh?"
	switch unit {
	case "pack":
		format = "How much is in one package of %s?"
	case "pcs":
	default:
		format = "How many grams of %s was that?"
	}
	question, _ := k.not(format, d.Name)
	return 0, &question
}

// amountOf understands what somebody had of a product. A share is one of the package, or of what they have shared.
func (k kitchen) amountOf(p domain.Product, had domain.Had, shared string) (amount float64, unit string, question *domain.Outcome) {
	d := p.ProductDraft
	switch {
	case had.Percent > 0:
		whole := domain.Had{Unit: d.DefaultUnit}
		if together, ok := domain.ParseHad(shared); ok && together.Percent == 0 && together.Amount > 0 {
			whole = together
		} else if ok && together.Percent > 0 && p.Left() > 0 { // "half of what we have"
			whole.Amount = p.Left() * together.Percent / 100
		} else if d.Package != nil {
			if whole.Amount = *d.Package; p.Left() > 0 { // nobody can eat more than there is
				whole.Amount = min(whole.Amount, p.Left())
			}
		} else if whole.Amount = p.Left(); whole.Amount == 0 {
			whole = domain.Had{Amount: 1, Unit: "pack"}
		}
		amount, unit, question = k.amountOf(p, whole, "")
		return amount * had.Percent / 100, unit, question
	case had.Unit == "" && (d.DefaultUnit == "pcs" || had.Amount <= 10):
		had.Unit = "pcs"
	case had.Unit == "":
		had.Unit = d.DefaultUnit
	}
	_, question = k.grams(d, had.Amount, had.Unit)
	return had.Amount, had.Unit, question
}

// pieceWeight reads what one piece weighs.
func pieceWeight(text string) (*float64, error) {
	grams, unit, ok := domain.ParseAmount(text)
	if !ok || unit == "pcs" || unit == "pack" || grams <= 0 {
		return nil, fmt.Errorf("%w: piece must be a weight such as 20 g, and not %q", domain.ErrInvalid, text)
	}
	return &grams, nil
}

// same reports whether two amounts differ only by rounding.
func same(a, b float64) bool { return math.Abs(a-b) < 0.5 }

// said is the message of an error that a person may read. Everything else is a mistake of the app.
func said(err error) (string, bool) {
	for _, known := range []error{domain.ErrInvalid, domain.ErrConflict, domain.ErrNotFound} {
		if errors.Is(err, known) {
			return strings.TrimPrefix(err.Error(), known.Error()+": "), true
		}
	}
	return "", false
}
