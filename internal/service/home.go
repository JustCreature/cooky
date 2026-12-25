package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicHome is published when tasks or calendar events change.
const TopicHome = "home"

// Home manages kitchen tasks and calendar events.
type Home struct {
	repo      *repo.Home
	calendars *Calendars
	hub       *events.Hub
	zone      *time.Location
	now       func() time.Time
}

// NewHome returns a Home service. The zone decides when "today" starts and ends.
func NewHome(r *repo.Home, calendars *Calendars, hub *events.Hub, zone *time.Location, now func() time.Time) *Home {
	return &Home{repo: r, calendars: calendars, hub: hub, zone: zone, now: now}
}

// Today returns today's events and all tasks.
func (s *Home) Today(ctx context.Context) (events, tasks []domain.HomeItem, err error) {
	year, month, day := s.now().In(s.zone).Date()
	from := time.Date(year, month, day, 0, 0, 0, 0, s.zone)
	to := from.AddDate(0, 0, 1)
	if events, err = s.repo.Events(ctx, from, to); err != nil {
		return nil, nil, err
	}
	events = append(events, s.calendars.Between(from, to)...)
	slices.SortStableFunc(events, func(a, b domain.HomeItem) int {
		if a.AllDay != b.AllDay {
			if a.AllDay {
				return -1
			}
			return 1
		}
		return a.DueAt.Compare(*b.DueAt)
	})
	tasks, err = s.repo.Tasks(ctx)
	return events, tasks, err
}

// Add creates a task or an event.
func (s *Home) Add(ctx context.Context, item domain.HomeItem) (domain.HomeItem, error) {
	item.Title = strings.TrimSpace(item.Title)
	if item.Title == "" {
		return item, fmt.Errorf("%w: a title is required", domain.ErrInvalid)
	}
	if item.Type == domain.ItemCalendar && item.DueAt == nil {
		return item, fmt.Errorf("%w: a calendar event needs a time", domain.ErrInvalid)
	}
	item, err := s.repo.Create(ctx, item)
	return item, s.changed(err)
}

// SetCompleted checks or unchecks a task.
func (s *Home) SetCompleted(ctx context.Context, id int64, completed bool) error {
	return s.changed(s.repo.SetCompleted(ctx, id, completed))
}

// Delete removes a task or an event.
func (s *Home) Delete(ctx context.Context, id int64) error {
	return s.changed(s.repo.Delete(ctx, id))
}

func (s *Home) changed(err error) error {
	if err == nil {
		s.hub.Publish(TopicHome)
	}
	return err
}
