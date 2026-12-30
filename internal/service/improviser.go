package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/repo"
)

const (
	improvisation = "Improvisation" // until the dish has a name
	noteRetry     = 3 * time.Second
	noteTries     = 4
	longestSpeech = 5 // pauses, after which notes are read although somebody is still talking
)

// Improviser looks after dishes that people cook without a recipe. Notes are stored at once, and Gemini reads them in the background, and
// writes recipes of them.
type Improviser struct {
	repo     *repo.Improvisations
	timers   *repo.Timers
	recipes  *Recipes
	fridge   *Fridge
	settings *Settings
	quick    *gemini.Client // finds the ingredients in a note
	writing  *gemini.Client
	hub      *events.Hub
	zone     *time.Location
	now      func() time.Time

	wake  chan struct{}
	retry time.Duration
	pause time.Duration // of people, after which a sentence is complete

	mu          sync.Mutex
	first, last time.Time // when somebody said something that nobody has read yet
}

// NewImproviser returns an Improviser service.
func NewImproviser(r *repo.Improvisations, timers *repo.Timers, recipes *Recipes, fridge *Fridge, settings *Settings, quick, writing *gemini.Client, hub *events.Hub, zone *time.Location, now func() time.Time, pause time.Duration) *Improviser {
	return &Improviser{
		repo: r, timers: timers, recipes: recipes, fridge: fridge, settings: settings, quick: quick, writing: writing, hub: hub, zone: zone, now: now,
		wake: make(chan struct{}, 1), retry: min(noteRetry, pause), pause: pause, // without a pause, somebody only tests this
	}
}

// List returns all improvisations, the one on the stove first.
func (s *Improviser) List(ctx context.Context) ([]domain.ImprovisationSummary, error) {
	return s.repo.List(ctx)
}

// Meant returns the improvisation that is on the stove, and the one that somebody means with a name, or without one: then it is the same. Both can be nil.
func (s *Improviser) Meant(ctx context.Context, name string) (active, meant *domain.ImprovisationSummary, err error) {
	all, err := s.repo.List(ctx)
	if err != nil || len(all) == 0 {
		return nil, nil, err
	}
	if all[0].CookingSince != nil {
		active = &all[0]
	}
	for _, fits := range []func(title string) bool{ // "salad" is the "Salad", and not the "Tofu with salad"
		func(title string) bool { return plainWords(title) == plainWords(name) },
		func(title string) bool { return soundsLike(title, name) },
	} {
		if at := slices.IndexFunc(all, func(i domain.ImprovisationSummary) bool { return fits(i.Title) }); at >= 0 {
			return active, &all[at], nil
		}
	}
	return active, active, nil
}

// Get returns an improvisation with everything that is known about it.
func (s *Improviser) Get(ctx context.Context, id int64) (domain.Improvisation, error) {
	i, err := s.repo.Get(ctx, id)
	if err != nil {
		return i, err
	}
	draft, err := s.recipes.Get(ctx, id)
	i.Ingredients, i.Nutrition, i.CanUndo, i.CanRedo, i.Unknown = draft.Ingredients, draft.Nutrition, draft.CanUndo, draft.CanRedo, []string{}
	var amounts []string
	for _, item := range draft.Ingredients {
		if item.Amount == 0 {
			amounts = append(amounts, item.Name)
		}
		if item.Amount == 0 || slices.ContainsFunc(draft.Nutrition.Missing, func(m domain.Missing) bool { return m.Name == item.Name }) {
			i.Unknown = append(i.Unknown, item.Name)
		}
	}
	i.Questions = []string{}
	if len(amounts) > 0 {
		i.Questions = append(i.Questions, "How much is in it of "+strings.Join(amounts, ", ")+"?")
	}
	if len(i.Eaten) == 0 {
		i.Questions = append(i.Questions, "Who has eaten how much of it? It is in nobody's diary yet.")
	}
	return i, err
}

// Start begins to cook without a recipe, and returns the new improvisation. Another one that is on the stove is paused.
func (s *Improviser) Start(ctx context.Context, title string) (domain.Improvisation, error) {
	if title = strings.TrimSpace(title); strings.HasPrefix(strings.ToLower(title), "improvis") {
		title = "" // that is what a model calls it when people have not said a name
	}
	id, err := s.repo.Start(ctx, cmp.Or(title, improvisation), title != "", s.now().In(s.zone))
	if s.changed(err) != nil {
		return domain.Improvisation{}, err
	}
	return s.Get(ctx, id)
}

// Continue goes on with a paused improvisation. Another one that is on the stove is paused.
func (s *Improviser) Continue(ctx context.Context, id int64) error {
	return s.changed(s.repo.Continue(ctx, id, s.now().In(s.zone)))
}

// Finish pauses an improvisation, or changes who has eaten how much of a paused one. Nothing gets lost with that.
func (s *Improviser) Finish(ctx context.Context, id int64, meal *domain.MealLog) (domain.Improvisation, error) {
	i, err := s.repo.Get(ctx, id)
	if err != nil {
		return i, err
	}
	unread := slices.ContainsFunc(i.Notes, func(n domain.CookingNote) bool { return n.State == domain.NotePending })
	err = s.repo.Finish(ctx, id, s.now().In(s.zone), meal, func(title string, parts []domain.DishPart) ([]domain.MacroEntry, error) {
		known := slices.ContainsFunc(parts, func(p domain.DishPart) bool { return p.Whole.Kcal > 0 })
		if !known && !unread { // otherwise the diary follows, when the last notes are read
			return nil, errNothingUsed
		}
		return served(title, parts, *meal), nil
	})
	if s.changed(err) != nil {
		return i, err
	}
	return s.Get(ctx, id)
}

// Split makes a dish of its own of a part of an improvisation.
func (s *Improviser) Split(ctx context.Context, id int64, split domain.Split) (domain.Improvisation, error) {
	i, err := s.Get(ctx, id)
	if err != nil {
		return i, err
	}
	split.Title, split.RestTitle = strings.TrimSpace(split.Title), strings.TrimSpace(split.RestTitle)
	switch moved := len(split.IngredientIDs) + len(split.NoteIDs); {
	case split.Title == "":
		return i, fmt.Errorf("%w: the new dish needs a name", domain.ErrInvalid)
	case moved == 0:
		return i, fmt.Errorf("%w: say which ingredients or notes belong to %s", domain.ErrInvalid, split.Title)
	case moved == len(i.Ingredients)+len(i.Notes):
		return i, fmt.Errorf("%w: nothing would be left of %s. Rename it instead", domain.ErrInvalid, i.Title)
	}
	id, err = s.repo.Split(ctx, id, split, s.now().In(s.zone))
	if s.changed(err) != nil {
		return i, err
	}
	return s.Get(ctx, id)
}

// Merge puts all of another improvisation into this one. The other one is gone then.
func (s *Improviser) Merge(ctx context.Context, id, other int64) (domain.Improvisation, error) {
	if id == other {
		return domain.Improvisation{}, fmt.Errorf("%w: these are the same dish", domain.ErrInvalid)
	}
	if err := s.changed(s.repo.Merge(ctx, id, other)); err != nil {
		return domain.Improvisation{}, err
	}
	return s.Get(ctx, id)
}

// Delete forgets an improvisation. Its recipe and what the diary says stay.
func (s *Improviser) Delete(ctx context.Context, id int64) error {
	return s.changed(s.repo.Delete(ctx, id))
}

func (s *Improviser) changed(err error) error {
	if err == nil {
		for _, topic := range []string{TopicCooking, TopicRecipes, TopicFridge, TopicMacros} {
			s.hub.Publish(topic)
		}
	}
	return err
}

// Note stores what somebody does or adds.
func (s *Improviser) Note(ctx context.Context, id int64, text string) error {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || len([]rune(text)) > domain.LongestNote {
		return fmt.Errorf("%w: a note has up to %d letters", domain.ErrInvalid, domain.LongestNote)
	}
	if err := s.add(ctx, id, domain.CookingNote{Kind: domain.NoteSaid, Text: text, State: domain.NotePending}); err != nil {
		return err
	}
	s.mu.Lock()
	if s.last = time.Now(); s.first.IsZero() {
		s.first = s.last
	}
	s.mu.Unlock()
	s.awake()
	return nil
}

func (s *Improviser) add(ctx context.Context, id int64, n domain.CookingNote) error {
	n.At = s.now()
	err := s.repo.AddNote(ctx, id, n)
	if err == nil {
		s.hub.Publish(TopicCooking)
	}
	return err
}

// TimerDid writes down what happened to a timer, because the recipe needs that.
func (s *Improviser) TimerDid(ctx context.Context, id int64, what string) {
	if err := s.add(ctx, id, domain.CookingNote{Kind: domain.NoteTimer, Text: what, State: domain.NoteDone}); err != nil {
		slog.WarnContext(ctx, "a timer is missing in the notes", "err", err)
	}
}

// ReadAgain looks for the ingredients of a note that could not be read.
func (s *Improviser) ReadAgain(ctx context.Context, id, note int64) error {
	err := s.repo.ReadAgain(ctx, id, note)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("%w: there is no such note that failed", err)
	}
	s.awake()
	return s.changed(err)
}

// RemoveNote forgets a note. What it has added to the dish stays there.
func (s *Improviser) RemoveNote(ctx context.Context, id, note int64) error {
	return s.changed(s.repo.RemoveNote(ctx, id, note))
}

// Write lets Gemini write the recipe in the background, or write it again. The improvisation says how that went. With a title, both get this name.
func (s *Improviser) Write(ctx context.Context, id int64, title string) error {
	i, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(i.Notes, func(n domain.CookingNote) bool { return n.Kind == domain.NoteSaid }) {
		return fmt.Errorf("%w: nobody has said yet what they did", domain.ErrInvalid)
	}
	if i.RecipeID != nil {
		if recipe, err := s.recipes.Get(ctx, *i.RecipeID); err != nil {
			return err
		} else if recipe.IsLocked {
			return fmt.Errorf("%w: %s is locked. Open its lock on the screen first", domain.ErrConflict, recipe.Title)
		}
	}
	if title = strings.TrimSpace(title); title != "" {
		if err := s.repo.Rename(ctx, id, title); err != nil {
			return err
		}
	}
	if err := s.changed(s.repo.SetWriting(ctx, id, domain.WritingQueued)); err != nil {
		return err
	}
	s.awake()
	return nil
}

func (s *Improviser) awake() {
	select {
	case s.wake <- struct{}{}:
	default: // already awake
	}
}

// Situation says what they improvise, for the voice. It is empty when they do not.
func (s *Improviser) Situation(ctx context.Context) (string, error) {
	all, err := s.repo.List(ctx)
	if err != nil || len(all) == 0 {
		return "", err
	}
	var b strings.Builder
	if all[0].CookingSince != nil {
		i, err := s.Get(ctx, all[0].ID)
		if err != nil {
			return "", err
		}
		b.WriteString("They improvise a dish, without a recipe: \"" + i.Title + "\". While they cook, they tell the assistant what they do, what they add, what was wrong before, such as \"no, it was 100 grams\", and when they have finished. " +
			"What they do, add or correct is a \"note\", and the app makes a recipe of all notes. ")
		for _, n := range i.Notes[max(0, len(i.Notes)-6):] {
			b.WriteString("\nNoted: " + n.Text)
		}
		b.WriteString("\nIn the dish so far:\n")
		for _, item := range i.Ingredients {
			b.WriteString("- " + item.Name + " " + item.Quantity() + "\n")
		}
		all = all[1:]
	}
	if len(all) > 0 {
		b.WriteString("Improvisations that are paused, so they can go on with them:")
		for _, i := range all[:min(len(all), 10)] {
			b.WriteString(" \"" + i.Title + "\"")
		}
		b.WriteString(". What they add to one of these or correct about it is a \"note\" with its name as \"dish\".")
	}
	return b.String(), nil
}
