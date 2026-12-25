package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicMemories is published when memories are added or deleted.
const TopicMemories = "memories"

const (
	maxMemory     = 20_000 // characters
	importPause   = 10 * time.Minute
	storyRetry    = 15 * time.Minute
	storyRequests = `You tell a couple their "Memory of the Day" on the kitchen screen. Retell their note as a short, warm story with a wink:
2 to 4 sentences, addressed to them as "you", in the language of the note. Use your own words instead of repeating the note,
and end with a playful remark about it. The joke may comment on the facts but not add any: invent no names, places, events or details. If the note has a date, you may say how long ago it was.`
)

var fileDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// Memories keeps notes about the past and tells one of them every day.
type Memories struct {
	repo   *repo.Memories
	gemini *gemini.Client
	dir    string // text files to import
	hub    *events.Hub
	zone   *time.Location
	now    func() time.Time

	mu       sync.Mutex // one screen lets Gemini write the story, the others wait for it
	fallback domain.DailyMemory
	retryAt  time.Time
}

// NewMemories returns a Memories service that imports text files from dir.
func NewMemories(r *repo.Memories, g *gemini.Client, dir string, hub *events.Hub, zone *time.Location, now func() time.Time) *Memories {
	return &Memories{repo: r, gemini: g, dir: dir, hub: hub, zone: zone, now: now}
}

// List returns all memories.
func (s *Memories) List(ctx context.Context) ([]domain.Memory, error) { return s.repo.List(ctx) }

// Add stores a memory.
func (s *Memories) Add(ctx context.Context, m domain.Memory) (domain.Memory, error) {
	m, err := validMemory(m)
	if err != nil {
		return m, err
	}
	if m, err = s.repo.Create(ctx, m); err == nil {
		s.hub.Publish(TopicMemories)
	}
	return m, err
}

func validMemory(m domain.Memory) (domain.Memory, error) {
	m.Text = strings.TrimSpace(m.Text)
	if m.Text == "" || len([]rune(m.Text)) > maxMemory {
		return m, fmt.Errorf("%w: a memory needs a text of up to %d characters", domain.ErrInvalid, maxMemory)
	}
	if m.EventDate != "" {
		if _, err := time.Parse(time.DateOnly, m.EventDate); err != nil {
			return m, fmt.Errorf("%w: the date must look like 2024-07-31", domain.ErrInvalid)
		}
	}
	return m, nil
}

// Delete removes a memory.
func (s *Memories) Delete(ctx context.Context, id int64) error {
	s.mu.Lock()
	if s.fallback.ID == id {
		s.fallback = domain.DailyMemory{}
	}
	s.mu.Unlock()
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.hub.Publish(TopicMemories)
	return nil
}

// Today returns the memory of the day, or ErrNotFound when there are no memories at all.
func (s *Memories) Today(ctx context.Context) (domain.DailyMemory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	day := now.In(s.zone).Format(time.DateOnly)
	today, err := s.repo.OfDay(ctx, day)
	if !errors.Is(err, domain.ErrNotFound) {
		return today, err
	}
	if s.fallback.ID != 0 && now.Before(s.retryAt) {
		return s.fallback, nil
	}
	if today.Memory, err = s.repo.Pick(ctx, day); err != nil {
		return today, err
	}
	if today.Story, err = s.tell(ctx, today.Memory, day); err != nil {
		slog.WarnContext(ctx, "memory of the day failed", "err", err)
		today.Story = today.Text // the note itself is good enough for now
		s.fallback, s.retryAt = today, now.Add(storyRetry)
		return today, nil
	}
	return today, s.repo.SaveDay(ctx, day, today)
}

func (s *Memories) tell(ctx context.Context, m domain.Memory, day string) (string, error) {
	var answer struct {
		Story string `json:"story"`
	}
	note := "Today is " + day + "."
	if m.EventDate != "" {
		note += " It happened on " + m.EventDate + "."
	}
	err := s.gemini.JSON(ctx, storyRequests, note+"\nNote:\n"+m.Text, object(map[string]any{"story": text()}, "story"), &answer)
	if err == nil && strings.TrimSpace(answer.Story) == "" {
		err = errors.New("empty story")
	}
	return strings.TrimSpace(answer.Story), err
}

// Run imports new text files until ctx ends.
func (s *Memories) Run(ctx context.Context) {
	for {
		if err := s.importFiles(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "import memories", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(importPause):
		}
	}
}

// importFiles reads every .txt and .md file once. A name like "2024-07-31 beach.txt" sets the date.
func (s *Memories) importFiles(ctx context.Context) error {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	known, err := s.repo.Imported(ctx)
	if err != nil {
		return err
	}
	added := false
	for _, file := range files {
		name := file.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if !file.Type().IsRegular() || (ext != ".txt" && ext != ".md") || slices.Contains(known, name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, name)) //nolint:gosec // the path comes from our own directory listing
		if err != nil {
			return err
		}
		m, err := validMemory(domain.Memory{Text: string(data), EventDate: fileDate.FindString(name)})
		if err != nil {
			slog.WarnContext(ctx, "memory file skipped", "file", name, "err", err)
			continue
		}
		if _, err := s.repo.Import(ctx, name, m); err != nil {
			return err
		}
		added = true
	}
	if added {
		s.hub.Publish(TopicMemories)
	}
	return nil
}
