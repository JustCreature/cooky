package service

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/ical"
)

const calendarPause = 10 * time.Minute

// Calendars mirrors calendars from elsewhere, for example Google Calendar. It only reads them.
type Calendars struct {
	client    *ical.Client
	addresses []string
	hub       *events.Hub

	mu     sync.Mutex
	latest map[string]ical.Calendar // by address; keeps the last good answer when a download fails
}

// NewCalendars returns a Calendars service for the given secret addresses.
func NewCalendars(client *ical.Client, addresses []string, hub *events.Hub) *Calendars {
	return &Calendars{client: client, addresses: addresses, hub: hub, latest: map[string]ical.Calendar{}}
}

// Between returns the events in [from, to).
func (s *Calendars) Between(from, to time.Time) []domain.HomeItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var items []domain.HomeItem
	for _, address := range s.addresses {
		for _, e := range s.latest[address].Between(from, to) {
			start := e.Start.UTC()
			items = append(items, domain.HomeItem{
				Type: domain.ItemCalendar, Title: e.Title, DueAt: &start, ReadOnly: true,
				AllDay: e.AllDay || e.Start.Before(from), // it also fills the morning when it began yesterday
			})
		}
	}
	return items
}

// Run downloads the calendars regularly until ctx ends.
func (s *Calendars) Run(ctx context.Context) {
	for len(s.addresses) > 0 {
		changed := false
		for i, address := range s.addresses {
			calendar, err := s.client.Fetch(ctx, address)
			if err != nil {
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "calendar sync failed", "number", i+1, "err", err)
				}
				continue
			}
			s.mu.Lock()
			changed = changed || !reflect.DeepEqual(s.latest[address], calendar)
			s.latest[address] = calendar
			s.mu.Unlock()
		}
		if changed {
			s.hub.Publish(TopicHome)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(calendarPause):
		}
	}
}
