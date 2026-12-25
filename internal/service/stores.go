package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicStores is published when a store map changes.
const TopicStores = "stores"

const (
	aisleRequest = `This photo shows one aisle or section of a supermarket, probably in Germany.
- "name": a short name for it, at most 40 characters. Use the sign with its number if there is one, for example "4 Pasta & Reis". Otherwise name what is sold there.
- "goods": the kinds of goods that you can see or that the sign mentions, separated by commas, in English and in the language of the signs.
- "found": false if the photo does not show a part of a shop.`

	placeRules = `Tell where to find shopping items in a supermarket. You get the aisles and the items as JSON.
Return for every item the id of the aisle where it most likely is. Judge by the goods of each aisle and by how German supermarkets are arranged.
Items and goods can be in different languages. Use aisle 0 when none of the aisles fits.`
)

// Stores knows the way through supermarkets.
type Stores struct {
	repo    *repo.Stores
	fridge  *Fridge
	gemini  *gemini.Client
	uploads *Uploads
	hub     *events.Hub

	mu sync.Mutex // several screens must not ask Gemini for the same items
}

// NewStores returns a Stores service.
func NewStores(r *repo.Stores, fridge *Fridge, g *gemini.Client, uploads *Uploads, hub *events.Hub) *Stores {
	return &Stores{repo: r, fridge: fridge, gemini: g, uploads: uploads, hub: hub}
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
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 60 {
		return domain.Store{}, fmt.Errorf("%w: a store needs a name of up to 60 characters", domain.ErrInvalid)
	}
	id, err := s.repo.Ensure(ctx, name)
	if err != nil {
		return domain.Store{}, err
	}
	s.hub.Publish(TopicStores)
	return s.Get(ctx, id)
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
	if len(photo) > 0 {
		if err := s.look(ctx, photo, &aisle); err != nil {
			return aisle, err
		}
	}
	if aisle.Name == "" {
		return aisle, fmt.Errorf("%w: an aisle needs a name or a photo", domain.ErrInvalid)
	}
	if err := s.repo.AddAisle(ctx, store, aisle); err != nil {
		s.uploads.Remove(ctx, aisle.Photo)
		return aisle, err
	}
	s.hub.Publish(TopicStores)
	return aisle, nil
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
	if err := s.gemini.JSON(ctx, "You draw maps of supermarkets.", aisleRequest, schema, &seen, gemini.Attachment{MIME: "image/jpeg", Data: large}); err != nil {
		return err
	}
	if !seen.Found {
		return fmt.Errorf("%w: this photo does not show an aisle", domain.ErrInvalid)
	}
	aisle.Goods = seen.Goods
	if aisle.Name == "" {
		aisle.Name = strings.TrimSpace(seen.Name)
	}
	aisle.Photo, err = s.uploads.saveImage(photo)
	return err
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
	s.mu.Lock()
	defer s.mu.Unlock()
	route := domain.Route{Stops: []domain.Stop{}, Others: []domain.ShoppingItem{}}
	store, err := s.Get(ctx, id)
	if err != nil {
		return route, err
	}
	items, err := s.fridge.ShoppingList(ctx)
	if err != nil {
		return route, err
	}
	items = slices.DeleteFunc(items, func(i domain.ShoppingItem) bool { return i.IsBought })
	places, err := s.repo.Places(ctx, id)
	if err != nil {
		return route, err
	}
	if err := s.place(ctx, store, items, places); err != nil {
		slog.WarnContext(ctx, "placing shopping items failed", "err", err)
		route.Busy = true
	}
	for _, aisle := range store.Aisles {
		stop := domain.Stop{Aisle: aisle.Name}
		for _, item := range items {
			if places[itemKey(item)] == aisle.ID {
				stop.Items = append(stop.Items, item)
			}
		}
		if len(stop.Items) > 0 {
			route.Stops = append(route.Stops, stop)
		}
	}
	for _, item := range items {
		if places[itemKey(item)] == 0 {
			route.Others = append(route.Others, item)
		}
	}
	return route, nil
}

func itemKey(item domain.ShoppingItem) string { return strings.ToLower(strings.TrimSpace(item.Name)) }

// place asks Gemini for the items that were never on the list before, and adds them to places.
func (s *Stores) place(ctx context.Context, store domain.Store, items []domain.ShoppingItem, places map[string]int64) error {
	type entry struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Goods string `json:"goods,omitempty"`
	}
	var question struct {
		Aisles []entry `json:"aisles"`
		Items  []entry `json:"items"`
	}
	var names []string
	for _, item := range items {
		name := itemKey(item)
		if _, known := places[name]; !known && !slices.Contains(names, name) {
			names = append(names, name)
			question.Items = append(question.Items, entry{ID: int64(len(names)), Name: item.Name, Goods: item.StoreCategory})
		}
	}
	if len(names) == 0 || len(store.Aisles) == 0 {
		return nil
	}
	for _, a := range store.Aisles {
		question.Aisles = append(question.Aisles, entry{a.ID, a.Name, a.Goods})
	}
	raw, err := json.Marshal(question)
	if err != nil {
		return err
	}
	var answer struct {
		Places []struct{ Item, Aisle int64 }
	}
	number := map[string]any{"type": "integer"}
	schema := object(map[string]any{"places": list(object(map[string]any{"item": number, "aisle": number}, "item", "aisle"))}, "places")
	if err := s.gemini.JSON(ctx, placeRules, string(raw), schema, &answer); err != nil {
		return err
	}
	for _, p := range answer.Places {
		known := p.Aisle == 0 || slices.ContainsFunc(store.Aisles, func(a domain.Aisle) bool { return a.ID == p.Aisle })
		if p.Item < 1 || p.Item > int64(len(names)) || !known {
			continue // Gemini only suggests
		}
		name := names[p.Item-1]
		if err := s.repo.SavePlace(ctx, store.ID, name, p.Aisle); err != nil {
			return err
		}
		places[name] = p.Aisle
	}
	return nil
}
