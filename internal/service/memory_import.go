package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	maxPostList  = 100 << 20 // bytes
	shortCaption = 15        // letters; "🍜 yummy" does not tell enough for a story
)

// memoryImport is one look at the folder with the memories.
type memoryImport struct {
	*Memories
	*exports
	known   map[string]bool // files that were read before
	busy    bool            // Gemini does not answer, so photos without a text have to wait for the next round
	asked   bool            // Gemini has described the current photo
	added   int
	waiting int
}

// exports is what the lists of posts say. It is kept between two looks at the folder, because reading the lists of a
// large export takes a lot of memory.
type exports struct {
	instagram *instagram
	files     string // the lists with their sizes and dates
}

type postListFile struct {
	name string
	size int64
}

// importFiles reads every text and picture once, also in subdirectories. A name like "2024-07-31 beach.txt" sets the date.
// Exports from Instagram bring their own captions and dates.
func (s *Memories) importFiles(ctx context.Context, before *exports) error {
	names, err := s.repo.Imported(ctx)
	if err != nil {
		return err
	}
	round := memoryImport{
		Memories: s, exports: before, known: make(map[string]bool, len(names)),
	}
	for _, name := range names {
		round.known[name] = true
	}
	if err := round.readPostLists(ctx); err != nil {
		return err
	}
	err = s.walk(ctx, round.importFile)
	if round.added > 0 || round.waiting > 0 {
		slog.InfoContext(ctx, "imported memories", "new", round.added, "waiting_for_gemini", round.waiting)
	}
	if round.added > 0 {
		s.hub.Publish(TopicMemories)
	}
	return err
}

// walk visits all files, but nothing that is hidden: trash, thumbnails and the like.
func (s *Memories) walk(ctx context.Context, visit func(ctx context.Context, name string, info fs.FileInfo) error) error {
	return filepath.WalkDir(s.dir, func(path string, file fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // the directory is optional
		}
		if err != nil || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		if strings.HasPrefix(file.Name(), ".") {
			if file.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !file.Type().IsRegular() {
			return nil
		}
		name, err := filepath.Rel(s.dir, path)
		if err != nil {
			return err
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		return visit(ctx, name, info)
	})
}

// readPostLists reads the lists of posts, unless they are the same as the last time.
func (r *memoryImport) readPostLists(ctx context.Context) error {
	var lists []postListFile
	var files strings.Builder
	if err := r.walk(ctx, func(_ context.Context, name string, info fs.FileInfo) error {
		if isPostList(name) {
			lists = append(lists, postListFile{name, info.Size()})
			fmt.Fprintln(&files, name, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	}); err != nil {
		return err
	}
	if r.instagram != nil && files.String() == r.files {
		return nil
	}
	r.instagram = &instagram{posts: map[string]post{}, parts: map[string]bool{}, zone: r.zone}
	r.files = files.String()
	for _, list := range lists {
		if list.size > maxPostList {
			slog.WarnContext(ctx, "instagram file skipped, it is too large", "file", list.name, "bytes", list.size)
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.dir, list.name)) //nolint:gosec // our own directory listing
		if err != nil {
			r.files = "" // the next round looks again
			return err
		}
		if err := r.instagram.add(list.name, data); err != nil {
			slog.WarnContext(ctx, "instagram file skipped", "file", list.name, "err", err)
		}
	}
	return nil
}

func (r *memoryImport) importFile(ctx context.Context, name string, info fs.FileInfo) error {
	if r.known[name] {
		return nil
	}
	r.asked = false
	m, err := r.read(ctx, name, info.Size())
	switch {
	case errors.Is(err, domain.ErrUnavailable):
		r.busy, r.waiting = true, r.waiting+1
		return nil // the next round looks again
	case errors.Is(err, domain.ErrInvalid):
		slog.WarnContext(ctx, "memory file skipped", "file", name, "err", err)
		if r.now().Sub(info.ModTime()) < importPause {
			return nil // it may still be copied, so the next round looks again
		}
		return r.repo.Skip(ctx, name)
	case err != nil || m.Text == "":
		return err
	}
	if _, err := r.repo.Import(ctx, name, m); err != nil {
		r.uploads.Remove(ctx, m.Photo)
		return err
	}
	r.added++
	if !r.asked {
		return nil
	}
	r.hub.Publish(TopicMemories) // a large library takes hours, so show every photo at once
	select {                     // free keys allow only a few requests per minute
	case <-ctx.Done():
	case <-time.After(photoPause):
	}
	return nil
}

// read returns an empty memory for files that are none.
func (r *memoryImport) read(ctx context.Context, name string, size int64) (domain.Memory, error) {
	m := domain.Memory{EventDate: fileDate.FindString(filepath.Base(name))}
	p, found, foreign := r.instagram.find(name)
	switch {
	case foreign:
		return domain.Memory{}, nil
	case found:
		m.Text, m.EventDate = p.caption, p.date
		if !p.picture { // a video: only the caption is a memory
			if p.caption == "" {
				return domain.Memory{}, nil
			}
			return validMemory(m)
		}
	}
	if isHEIC(name) {
		return domain.Memory{}, fmt.Errorf("%w: HEIC photos cannot be read, docs/memories.md says how to convert them", domain.ErrInvalid)
	}
	picture, limit := isPicture(name), int64(maxPhotoFile)
	if !picture {
		if ext := strings.ToLower(filepath.Ext(name)); ext != ".txt" && ext != ".md" {
			return domain.Memory{}, nil
		}
		limit = maxMemoryFile
	}
	if size > limit {
		return domain.Memory{}, fmt.Errorf("%w: the file has %d bytes, the limit is %d", domain.ErrInvalid, size, limit)
	}
	describe := picture && letters(m.Text) < shortCaption
	if describe && r.busy {
		return domain.Memory{}, domain.ErrUnavailable
	}
	data, err := os.ReadFile(filepath.Join(r.dir, name)) //nolint:gosec // our own directory listing
	if err != nil {
		return domain.Memory{}, err
	}
	if !picture {
		m.Text = string(data)
		return validMemory(m)
	}
	r.asked = describe
	return r.look(ctx, m, data, describe)
}

func letters(text string) int {
	n := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}
