package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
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
and end with a playful remark about it. The joke may comment on the facts but not add any: invent no names, places, events or details. If the note has a date, you may say how long ago it was.`
)

var fileDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// Memories keeps notes about the past and tells one of them every day.
type Memories struct {
	repo    *repo.Memories
	gemini  *gemini.Client
	uploads *Uploads
	dir     string // files to import
	hub     *events.Hub
	zone    *time.Location
	now     func() time.Time

	mu      sync.Mutex // one screen lets Gemini write the story, the others wait for it
	retryAt time.Time  // when to ask Gemini again after a failure
}

// NewMemories returns a Memories service that imports files from dir.
func NewMemories(r *repo.Memories, g *gemini.Client, uploads *Uploads, dir string, hub *events.Hub, zone *time.Location, now func() time.Time) *Memories {
	return &Memories{repo: r, gemini: g, uploads: uploads, dir: dir, hub: hub, zone: zone, now: now}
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
	err := s.gemini.JSON(ctx, storyRequests, note+"\nNote:\n"+m.Text, object(map[string]any{"story": text()}, "story"), &answer)
	if err == nil && strings.TrimSpace(answer.Story) == "" {
		err = errors.New("empty story")
	}
	return strings.TrimSpace(answer.Story), err
}

// Run imports new files until ctx ends.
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

// importFiles reads every text and picture once, also in subdirectories. A name like "2024-07-31 beach.txt" sets the date.
func (s *Memories) importFiles(ctx context.Context) error {
	names, err := s.repo.Imported(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[name] = true
	}
	added := false
	defer func() {
		if added {
			s.hub.Publish(TopicMemories)
		}
	}()
	return filepath.WalkDir(s.dir, func(path string, file fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // the directory is optional
		}
		if err != nil || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		if strings.HasPrefix(file.Name(), ".") {
			if file.IsDir() {
				return fs.SkipDir // trash, thumbnails and the like
			}
			return nil
		}
		name, err := filepath.Rel(s.dir, path)
		if err != nil || !file.Type().IsRegular() || known[name] {
			return err
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		m, err := s.readFile(ctx, path, info.Size())
		if errors.Is(err, domain.ErrInvalid) {
			slog.WarnContext(ctx, "memory file skipped", "file", name, "err", err)
			if s.now().Sub(info.ModTime()) < importPause {
				return nil // it may still be copied, so the next round looks again
			}
			return s.repo.Skip(ctx, name)
		}
		if err != nil || m.Text == "" {
			return err // Gemini is busy or has no key: the next round continues here
		}
		if _, err := s.repo.Import(ctx, name, m); err != nil {
			s.uploads.Remove(ctx, m.Photo)
			return err
		}
		added = true
		if m.Photo == "" {
			return nil
		}
		s.hub.Publish(TopicMemories) // a large library takes hours, so show every photo at once
		select {                     // free keys allow only a few requests per minute
		case <-ctx.Done():
		case <-time.After(photoPause):
		}
		return nil
	})
}

// readFile returns an empty memory for files of other kinds.
func (s *Memories) readFile(ctx context.Context, path string, size int64) (domain.Memory, error) {
	picture, limit := false, int64(maxMemoryFile)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md":
	case ".jpg", ".jpeg", ".png", ".webp":
		picture, limit = true, maxPhotoFile
	default:
		return domain.Memory{}, nil
	}
	if size > limit {
		return domain.Memory{}, fmt.Errorf("%w: the file has %d bytes, the limit is %d", domain.ErrInvalid, size, limit)
	}
	data, err := os.ReadFile(path) //nolint:gosec // the path comes from our own directory listing
	if err != nil {
		return domain.Memory{}, err
	}
	m := domain.Memory{EventDate: fileDate.FindString(filepath.Base(path))}
	if !picture {
		m.Text = string(data)
		return validMemory(m)
	}
	return s.look(ctx, m, data)
}

// AddPhoto stores a memory with a picture. Gemini describes the picture when there is no text.
func (s *Memories) AddPhoto(ctx context.Context, m domain.Memory, photo []byte) (domain.Memory, error) {
	m, err := s.look(ctx, m, photo)
	if err != nil {
		return m, err
	}
	if m, err = s.Add(ctx, m); err != nil {
		s.uploads.Remove(ctx, m.Photo)
	}
	return m, err
}

const photoRequest = `Describe this photo for a household's diary, so that a story can be written from it later.
- "text": 1 to 3 plain sentences: the place, what is happening, and what stands out. Say "someone" or "two people" and never guess who they are.
- "writing": all readable writing on the photo, for example a sign, a menu or a handwritten note. Empty if there is none.
- "date": the day as YYYY-MM-DD, only if it is written on the photo. Otherwise empty.`

// look saves the picture and fills in what the memory does not say yet.
func (s *Memories) look(ctx context.Context, m domain.Memory, data []byte) (domain.Memory, error) {
	photo, err := images.DecodePhoto(data)
	if err != nil {
		return m, err
	}
	if m.EventDate == "" && !photo.Taken.IsZero() {
		m.EventDate = photo.Taken.Format(time.DateOnly)
	}
	if strings.TrimSpace(m.Text) == "" {
		var seen struct{ Text, Writing, Date string }
		large, err := images.JPEG(photo, 1600)
		if err != nil {
			return m, err
		}
		schema := object(map[string]any{"text": text(), "writing": text(), "date": text()}, "text", "writing", "date")
		err = s.gemini.JSON(ctx, "You look at the private photos of a household.", photoRequest, schema, &seen, gemini.Attachment{MIME: "image/jpeg", Data: large})
		if err != nil {
			return m, err
		}
		m.Text = strings.TrimSpace(seen.Text)
		if seen.Writing != "" {
			m.Text += "\nWriting on the photo: " + seen.Writing
		}
		if _, err := time.Parse(time.DateOnly, seen.Date); err == nil && m.EventDate == "" {
			m.EventDate = seen.Date
		}
	}
	if m, err = validMemory(m); err != nil {
		return m, err
	}
	m.Photo, err = s.uploads.saveImage(photo)
	return m, err
}
