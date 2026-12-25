// Package events fans out change notifications to connected screens.
package events

import "sync"

// Event tells clients that something changed. Clients refetch, so it carries no data.
type Event struct {
	Type string `json:"type"`
}

// Hub delivers published events to every subscriber.
type Hub struct {
	mu     sync.Mutex
	subs   map[chan Event]struct{}
	closed bool
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{subs: map[chan Event]struct{}{}} }

// Subscribe returns a channel of events and a function that ends the subscription.
// The channel is closed when the hub closes or when the subscriber falls too far behind;
// the client then reconnects and refetches, so no change is silently lost.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 16)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.drop(ch)
	}
}

// Publish sends an event of the given type to all subscribers without blocking.
func (h *Hub) Publish(eventType string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- Event{Type: eventType}:
		default:
			h.drop(ch)
		}
	}
}

// Watched tells whether any screen is connected.
func (h *Hub) Watched() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) > 0
}

// Close ends all subscriptions, which lets open streams finish during shutdown.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for ch := range h.subs {
		h.drop(ch)
	}
}

// drop must be called with the lock held.
func (h *Hub) drop(ch chan Event) {
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}
