package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicMemories is published when memories are added or deleted.
const TopicMemories = "memories"

const (
	maxMemory     = 20_000 // characters
	maxMemoryFile = maxMemory * utf8.UTFMax
	maxPhotoFile  = 32 << 20 // bytes, enough for a JPEG with the most pixels that the images package accepts
	importPause   = 10 * time.Minute
	storyRetry    = 15 * time.Minute
	photoPause    = 6 * time.Second
	storyRequests = `You tell a couple their "Memory of the Day" on the kitchen screen. Retell their note as a short, warm story with a wink:
2 to 4 sentences, addressed to them as "you", in the language of the note. Use your own words instead of repeating the note,
and end with a playful remark about it. The joke may comment on the facts but not add any: invent no names, places, events or details. If the note has a date, you may say how long ago it was.
If you know who it comes from, say so by name, such as "Alex wrote" or "on Alex's photo".`
)

var fileDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// Memories keeps notes about the past and tells one of them every day.
type Memories struct {
	repo    *repo.Memories
	people  *repo.Macros
	teller  *gemini.Client
	quick   *gemini.Client
	uploads *Uploads
	dir     string // files to import
	hub     *events.Hub
	zone    *time.Location
	now     func() time.Time

	mu      sync.Mutex // one screen lets Gemini write the story, the others wait for it
	retryAt time.Time  // when to ask Gemini again after a failure
}

// NewMemories returns a Memories service that imports files from dir. The teller writes one story a day, and the quick client
// describes the photos, which can be hundreds.
func NewMemories(r *repo.Memories, people *repo.Macros, teller, quick *gemini.Client, uploads *Uploads, dir string, hub *events.Hub, zone *time.Location, now func() time.Time) *Memories {
	return &Memories{repo: r, people: people, teller: teller, quick: quick, uploads: uploads, dir: dir, hub: hub, zone: zone, now: now}
}

// List returns all memories.
func (s *Memories) List(ctx context.Context) ([]domain.Memory, error) { return s.repo.List(ctx) }

// Add stores a memory.
func (s *Memories) Add(ctx context.Context, m domain.Memory) (domain.Memory, error) {
	m, err := validMemory(m)
	if err != nil {
		return m, err
	}
	return s.save(ctx, m, nil)
}

func (s *Memories) save(ctx context.Context, m domain.Memory, fingerprint []byte) (domain.Memory, error) {
	m, _, err := s.repo.Save(ctx, m, fingerprint, "")
	if err != nil {
		return m, err
	}
	s.hub.Publish(TopicMemories)
	return s.repo.Get(ctx, m.ID)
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
	m, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.uploads.Remove(ctx, m.Photo)
	s.hub.Publish(TopicMemories)
	return nil
}

// Today returns the memory of the day, or ErrNotFound when there are no memories at all. The memory is chosen once
// a day, also without Gemini. Until Gemini has told it, the note itself is the story.
func (s *Memories) Today(ctx context.Context) (domain.DailyMemory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	day := now.In(s.zone).Format(time.DateOnly)
	today, err := s.repo.OfDay(ctx, day)
	if errors.Is(err, domain.ErrNotFound) {
		if err = s.repo.Pick(ctx, day); err == nil {
			today, err = s.repo.OfDay(ctx, day)
		}
	}
	if err != nil || today.Story != "" {
		return today, err
	}
	if !now.Before(s.retryAt) {
		if today.Story, err = s.tell(ctx, today.Memory, day); err == nil {
			return today, s.repo.SaveStory(ctx, day, today)
		}
		slog.WarnContext(ctx, "memory of the day failed", "err", err)
		s.retryAt = now.Add(storyRetry)
	}
	today.Story = today.Text
	return today, nil
}

func (s *Memories) tell(ctx context.Context, m domain.Memory, day string) (string, error) {
	var answer struct {
		Story string `json:"story"`
	}
	note := "Today is " + day + "."
	if m.EventDate != "" {
		note += " It happened on " + m.EventDate + "."
	}
	if m.From != "" {
		note += " The note or its photo comes from " + m.From + "."
	}
	if m.Description != "" {
		note += " It belongs to: " + m.Description + "."
	}
	err := s.teller.JSON(ctx, storyRequests, note+"\nNote:\n"+m.Text, object(map[string]any{"story": text()}, "story"), &answer)
	if err == nil && strings.TrimSpace(answer.Story) == "" {
		err = errors.New("empty story")
	}
	return strings.TrimSpace(answer.Story), err
}

// Run imports new files until ctx ends.
func (s *Memories) Run(ctx context.Context) {
	before := &exports{texts: map[string]string{}}
	for {
		if err := s.importFiles(ctx, before); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "import memories", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(importPause):
		}
	}
}

// AddPhoto stores a memory with a picture. Gemini describes the picture when there is no text. When a memory has this photo already, the text is
// added to that one.
func (s *Memories) AddPhoto(ctx context.Context, m domain.Memory, photo []byte) (domain.Memory, error) {
	m, fingerprint, err := s.look(ctx, m, photo, strings.TrimSpace(m.Text) == "", true)
	if err != nil {
		return m, err
	}
	stored, err := s.save(ctx, m, fingerprint)
	if err != nil && m.ID == 0 {
		s.uploads.Remove(ctx, m.Photo)
	}
	return stored, err
}

const photoRequest = `Describe this photo for a household's diary, so that a story can be written from it later.
- "text": 1 to 3 plain sentences: the place, what is happening, and what stands out. Say "someone" or "two people" and never guess who they are.
- "writing": all readable writing on the photo, for example a sign, a menu or a handwritten note. Empty if there is none.
- "date": the day as YYYY-MM-DD, only if it is written on the photo. Otherwise empty.`

// errDeleted says that somebody has deleted the memory of a photo.
var errDeleted = errors.New("the memory of this photo was deleted")

// look returns the memory of a photo. A new one has its picture saved and comes with a fingerprint; with describe, Gemini adds what it sees.
// When a memory has the same photo already, it is that one, together with what is known now. With again, a deleted one counts as new.
func (s *Memories) look(ctx context.Context, m domain.Memory, data []byte, describe, again bool) (domain.Memory, []byte, error) {
	photo, err := images.DecodePhoto(data)
	if err != nil {
		return m, nil, err
	}
	m.Text = strings.TrimSpace(m.Text)
	if m.EventDate == "" && !photo.Taken.IsZero() {
		m.EventDate = photo.Taken.Format(time.DateOnly)
	}
	fingerprint := images.Fingerprint(photo)
	switch known, err := s.withPhoto(ctx, fingerprint); {
	case errors.Is(err, errDeleted) && again:
	case err != nil:
		return m, nil, err
	case known.ID != 0:
		known, err = validMemory(known.Joined(m))
		return known, nil, err
	}
	if describe {
		if m, err = s.describe(ctx, m, photo); err != nil {
			return m, nil, err
		}
	}
	if m, err = validMemory(m); err != nil {
		return m, nil, err
	}
	m.Photo, err = s.uploads.saveImage(photo)
	return m, fingerprint, err
}

// withPhoto returns the memory that has the same photo, or an empty one.
func (s *Memories) withPhoto(ctx context.Context, fingerprint []byte) (domain.Memory, error) {
	photos, err := s.repo.Photos(ctx)
	if err != nil {
		return domain.Memory{}, err
	}
	photos = slices.DeleteFunc(photos, func(p domain.MemoryPhoto) bool { return !images.Same(p.Fingerprint, fingerprint) })
	if len(photos) == 0 {
		return domain.Memory{}, nil
	}
	at := slices.IndexFunc(photos, func(p domain.MemoryPhoto) bool { return p.MemoryID != 0 })
	if at < 0 {
		return domain.Memory{}, errDeleted
	}
	return s.repo.Get(ctx, photos[at].MemoryID)
}

// describe adds what Gemini sees on a photo.
func (s *Memories) describe(ctx context.Context, m domain.Memory, photo images.Photo) (domain.Memory, error) {
	large, err := images.JPEG(photo, 1600)
	if err != nil {
		return m, err
	}
	var seen struct{ Text, Writing, Date string }
	schema := object(map[string]any{"text": text(), "writing": text(), "date": text()}, "text", "writing", "date")
	err = s.quick.JSON(ctx, "You look at the private photos of a household.", photoRequest, schema, &seen, gemini.Attachment{MIME: "image/jpeg", Data: large})
	if err != nil && (m.Text == "" || !errors.Is(err, domain.ErrInvalid)) { // invalid: Gemini refuses this photo for good
		return m, err
	}
	m.Text += "\n" + strings.TrimSpace(seen.Text)
	if seen.Writing != "" {
		m.Text += "\nWriting on the photo: " + seen.Writing
	}
	if _, err := time.Parse(time.DateOnly, seen.Date); err == nil && m.EventDate == "" {
		m.EventDate = seen.Date
	}
	return m, nil
}
