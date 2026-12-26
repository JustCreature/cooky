package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/sync/singleflight"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicStores is published when a store map changes.
const TopicStores = "stores"

const (
	maxPlaceName = 60 // characters of a store or an aisle, like in the API

	aisleRequest = `This photo shows one aisle or section of a supermarket in %s.
- "name": a short name for it, at most 40 characters. Use the sign with its number if there is one, for example "4 Pasta & Reis". Otherwise name what is sold there.
- "goods": the kinds of goods that you can see or that the sign mentions, separated by commas, in English and in the language of the signs.
- "found": false if the photo does not show a part of a shop.`

	placeRules = `Tell where to find shopping items in a supermarket. You get the aisles and the items as JSON.
Return for every item the id of the aisle where it most likely is. Judge by the goods of each aisle and by how supermarkets in %s are arranged.
Items and goods can be in different languages. Use aisle 0 when none of the aisles fits.`
)

// Stores knows the way through supermarkets.
type Stores struct {
	repo     *repo.Stores
	fridge   *Fridge
	gemini   *gemini.Client
	uploads  *Uploads
	settings *Settings
	hub      *events.Hub
	stopping <-chan struct{}

	asking singleflight.Group // by store: several screens must not ask Gemini for the same items
}

// NewStores returns a Stores service. Closing the stopping channel ends questions in progress.
func NewStores(r *repo.Stores, fridge *Fridge, g *gemini.Client, uploads *Uploads, settings *Settings, hub *events.Hub, stopping <-chan struct{}) *Stores {
	return &Stores{repo: r, fridge: fridge, gemini: g, uploads: uploads, settings: settings, hub: hub, stopping: stopping}
}

// List returns all stores.
func (s *Stores) List(ctx context.Context) ([]domain.Store, error) { return s.repo.List(ctx) }

// Get returns one store.
func (s *Stores) Get(ctx context.Context, id int64) (domain.Store, error) {
	return s.find(ctx, func(store domain.Store) bool { return store.ID == id })
}

// ByName returns the store with this name.
func (s *Stores) ByName(ctx context.Context, name string) (domain.Store, error) {
	return s.find(ctx, func(store domain.Store) bool { return strings.EqualFold(store.Name, strings.TrimSpace(name)) })
}

func (s *Stores) find(ctx context.Context, fits func(domain.Store) bool) (domain.Store, error) {
	stores, err := s.repo.List(ctx)
	if err != nil {
		return domain.Store{}, err
	}
	if i := slices.IndexFunc(stores, fits); i >= 0 {
		return stores[i], nil
	}
	return domain.Store{}, domain.ErrNotFound
}

// Add returns the store with this name and creates it when it is new.
func (s *Stores) Add(ctx context.Context, name string) (domain.Store, error) {
	name, err := storeName(name)
	if err != nil {
		return domain.Store{}, err
	}
	id, err := s.repo.Ensure(ctx, name)
	if err != nil {
		return domain.Store{}, err
	}
	s.hub.Publish(TopicStores)
	return s.Get(ctx, id)
}

func storeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxPlaceName {
		return "", fmt.Errorf("%w: a store needs a name of up to %d characters", domain.ErrInvalid, maxPlaceName)
	}
	return name, nil
}

// Delete removes a store and its photos.
func (s *Stores) Delete(ctx context.Context, id int64) error {
	store, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	for _, aisle := range store.Aisles {
		s.uploads.Remove(ctx, aisle.Photo)
	}
	s.hub.Publish(TopicStores)
	return nil
}

// AddAisle puts an aisle at the end of the way. With a photo, Gemini reads the signs and the shelves.
func (s *Stores) AddAisle(ctx context.Context, store int64, name string, photo []byte) (domain.Aisle, error) {
	aisle := domain.Aisle{Name: strings.TrimSpace(name)}
	if len([]rune(aisle.Name)) > maxPlaceName {
		return aisle, fmt.Errorf("%w: the name of an aisle can have up to %d characters", domain.ErrInvalid, maxPlaceName)
	}
	if len(photo) > 0 {
		if err := s.look(ctx, photo, &aisle); err != nil {
			return aisle, err
		}
	}
	if aisle.Name == "" {
		return aisle, fmt.Errorf("%w: an aisle needs a name or a photo", domain.ErrInvalid)
	}
	return aisle, s.saveAisle(ctx, store, aisle)
}

// AddPhoto puts the aisle on a photo at the end of the way through a store. A new store is created only when
// the photo shows an aisle. It returns the store with all its aisles, and the new one.
func (s *Stores) AddPhoto(ctx context.Context, name string, photo []byte) (store domain.Store, aisle domain.Aisle, err error) {
	if name, err = storeName(name); err != nil {
		return store, aisle, err
	}
	if err = s.look(ctx, photo, &aisle); err != nil {
		return store, aisle, err
	}
	if store, err = s.Add(ctx, name); err != nil {
		s.uploads.Remove(ctx, aisle.Photo)
		return store, aisle, err
	}
	if err = s.saveAisle(ctx, store.ID, aisle); err != nil {
		return store, aisle, err
	}
	store, err = s.Get(ctx, store.ID)
	return store, aisle, err
}

func (s *Stores) saveAisle(ctx context.Context, store int64, aisle domain.Aisle) error {
	if err := s.repo.AddAisle(ctx, store, aisle); err != nil {
		s.uploads.Remove(ctx, aisle.Photo)
		return err
	}
	s.hub.Publish(TopicStores)
	return nil
}

func (s *Stores) look(ctx context.Context, data []byte, aisle *domain.Aisle) error {
	photo, err := images.DecodePhoto(data)
	if err != nil {
		return err
	}
	large, err := images.JPEG(photo, 1600)
	if err != nil {
		return err
	}
	var seen struct {
		Name, Goods string
		Found       bool
	}
	schema := object(map[string]any{"name": text(), "goods": text(), "found": map[string]any{"type": "boolean"}}, "name", "goods", "found")
	if err := s.gemini.JSON(ctx, "You draw maps of supermarkets.", fmt.Sprintf(aisleRequest, s.settings.country), schema, &seen, gemini.Attachment{MIME: "image/jpeg", Data: large}); err != nil {
		return err
	}
	if aisle.Name == "" {
		aisle.Name = shorten(seen.Name, maxPlaceName)
	}
	if !seen.Found || aisle.Name == "" {
		return fmt.Errorf("%w: this photo does not show an aisle", domain.ErrInvalid)
	}
	aisle.Goods = seen.Goods
	aisle.Photo, err = s.uploads.saveImage(photo)
	return err
}

// shorten cuts a text after the last word that fits, or inside a word that is too long itself.
func shorten(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	short := string(runes[:limit+1]) // a space right after the limit means that the last word fits
	if end := strings.LastIndexFunc(short, unicode.IsSpace); end > 0 {
		return strings.TrimSpace(short[:end])
	}
	return string(runes[:limit])
}

// DeleteAisle removes an aisle.
func (s *Stores) DeleteAisle(ctx context.Context, store, aisle int64) error {
	found, err := s.Get(ctx, store)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteAisle(ctx, store, aisle); err != nil {
		return err
	}
	for _, a := range found.Aisles {
		if a.ID == aisle {
			s.uploads.Remove(ctx, a.Photo)
		}
	}
	s.hub.Publish(TopicStores)
	return nil
}

// MoveUp puts an aisle one place earlier.
func (s *Stores) MoveUp(ctx context.Context, store, aisle int64) error {
	found, err := s.Get(ctx, store)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(found.Aisles, func(a domain.Aisle) bool { return a.ID == aisle })
	if i < 0 {
		return domain.ErrNotFound
	}
	if i == 0 {
		return nil
	}
	if err := s.repo.Swap(ctx, store, aisle, found.Aisles[i-1].ID); err != nil {
		return err
	}
	s.hub.Publish(TopicStores)
	return nil
}

// Route returns the open shopping items in walking order.
func (s *Stores) Route(ctx context.Context, id int64) (domain.Route, error) {
	route := domain.Route{Stops: []domain.Stop{}, Others: []domain.ShoppingItem{}}
	t, err := s.trip(ctx, id)
	if err != nil {
		return route, err
	}
	// The second round is for items and aisles that somebody added during the first one.
	for round := 0; round < 2 && len(t.unknown) > 0; round++ {
		failure := s.place(ctx, id)
		if t, err = s.trip(ctx, id); err != nil {
			return route, err
		}
		if failure != nil && !errors.Is(failure, domain.ErrConflict) {
			slog.WarnContext(ctx, "placing shopping items failed", "err", failure)
			break
		}
	}
	route.Busy = len(t.unknown) > 0
	for _, aisle := range t.store.Aisles {
		stop := domain.Stop{Aisle: aisle.Name}
		for _, item := range t.items {
			if t.places[itemKey(item)] == aisle.ID {
				stop.Items = append(stop.Items, item)
			}
		}
		if len(stop.Items) > 0 {
			route.Stops = append(route.Stops, stop)
		}
	}
	for _, item := range t.items {
		if t.places[itemKey(item)] == 0 {
			route.Others = append(route.Others, item)
		}
	}
	return route, nil
}

// trip is what has to be bought in a store, and where it is as far as we know.
type trip struct {
	store   domain.Store
	items   []domain.ShoppingItem // the open ones
	places  map[string]int64
	unknown []domain.ShoppingItem // items that only Gemini can place, every name once
}

func (s *Stores) trip(ctx context.Context, id int64) (trip, error) {
	var t trip
	var err error
	if t.store, err = s.Get(ctx, id); err != nil {
		return t, err
	}
	if t.items, err = s.fridge.ShoppingList(ctx); err != nil {
		return t, err
	}
	t.items = slices.DeleteFunc(t.items, func(i domain.ShoppingItem) bool { return i.IsBought })
	if t.places, err = s.repo.Places(ctx, id); err != nil || len(t.store.Aisles) == 0 {
		return t, err
	}
	asked := map[string]bool{}
	for _, item := range t.items {
		name := itemKey(item)
		if _, known := t.places[name]; !known && !asked[name] {
			asked[name] = true
			t.unknown = append(t.unknown, item)
		}
	}
	return t, nil
}

func itemKey(item domain.ShoppingItem) string { return strings.ToLower(strings.TrimSpace(item.Name)) }

// place finds the aisles of new items. Everyone who needs them for the same store waits for one question to Gemini.
func (s *Stores) place(ctx context.Context, id int64) error {
	answer := s.asking.DoChan(strconv.FormatInt(id, 10), func() (any, error) {
		ctx, cancel := detach(ctx, s.stopping) // the others still need the answer when the first screen disconnects
		defer cancel()
		t, err := s.trip(ctx, id)
		if err != nil || len(t.unknown) == 0 {
			return nil, err
		}
		places, err := s.askForPlaces(ctx, t)
		if err != nil {
			return nil, err
		}
		return nil, s.repo.SavePlaces(ctx, t.store, places)
	})
	select {
	case a := <-answer:
		return a.Err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// askForPlaces lets Gemini find the aisles of the unknown items.
func (s *Stores) askForPlaces(ctx context.Context, t trip) (map[string]int64, error) {
	type entry struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Goods string `json:"goods,omitempty"`
	}
	var question struct {
		Aisles []entry `json:"aisles"`
		Items  []entry `json:"items"`
	}
	for i, item := range t.unknown {
		question.Items = append(question.Items, entry{ID: int64(i) + 1, Name: item.Name, Goods: item.StoreCategory})
	}
	for _, a := range t.store.Aisles {
		question.Aisles = append(question.Aisles, entry{a.ID, a.Name, a.Goods})
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Places []struct{ Item, Aisle int64 }
	}
	number := map[string]any{"type": "integer"}
	schema := object(map[string]any{"places": list(object(map[string]any{"item": number, "aisle": number}, "item", "aisle"))}, "places")
	if err := s.gemini.JSON(ctx, fmt.Sprintf(placeRules, s.settings.country), string(raw), schema, &answer); err != nil {
		return nil, err
	}
	places := map[string]int64{}
	for _, p := range answer.Places {
		known := p.Aisle == 0 || slices.ContainsFunc(t.store.Aisles, func(a domain.Aisle) bool { return a.ID == p.Aisle })
		if p.Item < 1 || p.Item > int64(len(t.unknown)) || !known {
			continue // Gemini only suggests
		}
		places[itemKey(t.unknown[p.Item-1])] = p.Aisle
	}
	return places, nil
}
