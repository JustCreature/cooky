package service

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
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
	maxTextFile  = 20 << 20  // bytes of a file with many texts
	shortCaption = 15        // letters; "🍜 yummy" does not tell enough for a story
)

// memoryImport is one look at the folder with the memories.
type memoryImport struct {
	*Memories
	*exports
	known   map[string]bool // files and texts that were read before
	people  []domain.Profile
	busy    bool // Gemini does not answer or is not asked yet, so photos without a text have to wait
	asked   bool // Gemini has described the current photo
	added   int
	waiting int
}

// exports is what the lists of posts say. It is kept between two looks at the folder, because reading the lists of a
// large export takes a lot of memory.
type exports struct {
	instagram *instagram
	files     string            // the lists with their sizes and dates
	texts     map[string]string // the size and date of each file with texts that was read
}

type postListFile struct {
	name string
	size int64
}

// importFiles reads every text and picture once, also in subdirectories. A name like "2024-07-31 beach.txt" sets the date.
// Exports from Instagram bring their own captions and dates. What has a text comes first: then a photo that lies in the library as well
// needs no description from Gemini.
func (s *Memories) importFiles(ctx context.Context, before *exports) error {
	names, err := s.repo.Imported(ctx)
	if err != nil {
		return err
	}
	people, err := s.people.Profiles(ctx)
	if err != nil {
		return err
	}
	round := memoryImport{
		Memories: s, exports: before, known: make(map[string]bool, len(names)), people: people,
	}
	for _, name := range names {
		round.known[name] = true
	}
	if err := round.readPostLists(ctx); err != nil {
		return err
	}
	for _, round.busy = range []bool{true, false} {
		round.waiting = 0
		if err = s.walk(ctx, round.importFile); err != nil {
			break
		}
	}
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
	if r.isTextFile(name) {
		return r.importTexts(ctx, name, info)
	}
	r.asked = false
	m, fingerprint, err := r.read(ctx, name, info.Size())
	switch {
	case errors.Is(err, errDeleted):
		r.known[name] = true
		return r.repo.Skip(ctx, name)
	case errors.Is(err, domain.ErrUnavailable):
		r.busy, r.waiting = true, r.waiting+1
		return nil // the next round looks again
	case errors.Is(err, domain.ErrInvalid):
		slog.WarnContext(ctx, "memory file skipped", "file", name, "err", err)
		r.known[name] = true
		if r.now().Sub(info.ModTime()) < importPause {
			return nil // it may still be copied, so the next round looks again
		}
		return r.repo.Skip(ctx, name)
	case err != nil || m.Text == "":
		return err
	}
	if _, _, err := r.repo.Save(ctx, m, fingerprint, name); err != nil {
		if m.ID == 0 {
			r.uploads.Remove(ctx, m.Photo)
		}
		return err
	}
	r.known[name] = true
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

// textFile is a file with many texts, such as {"description": "Notes from our trips", "texts": ["We got lost in Lisbon", "2024-07-31 ..."]}.
type textFile struct {
	Description string   `json:"description"`
	Texts       []string `json:"texts"`
}

// isTextFile reports whether a file may be a textFile. The files of an export are nobody's business.
func (r *memoryImport) isTextFile(name string) bool {
	if strings.ToLower(filepath.Ext(name)) != ".json" || isPostList(name) {
		return false
	}
	_, _, foreign := r.instagram.find(name)
	return !foreign
}

// importTexts makes a memory of every text that no file had before. So people can add texts to a file, or move it.
func (r *memoryImport) importTexts(ctx context.Context, name string, info fs.FileInfo) error {
	version := fmt.Sprint(info.Size(), " ", info.ModTime().UnixNano())
	if r.texts[name] == version {
		return nil
	}
	if info.Size() > maxTextFile {
		slog.WarnContext(ctx, "memory file skipped, it is too large", "file", name, "bytes", info.Size())
		r.texts[name] = version
		return nil
	}
	data, err := os.ReadFile(filepath.Join(r.dir, name)) //nolint:gosec // our own directory listing
	if err != nil {
		return err
	}
	var file textFile
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &file); err != nil {
		slog.WarnContext(ctx, `memory file skipped, it must look like {"description": "...", "texts": ["...", "..."]}`, "file", name, "err", err)
		if r.now().Sub(info.ModTime()) >= importPause { // otherwise it may still be copied, so the next round looks again
			r.texts[name] = version
		}
		return nil // also when only one of the texts is broken: the log says that the file was skipped
	}
	person := cmp.Or(personIn(file.Description, r.people), r.owner(name))
	for i, text := range file.Texts {
		source := fmt.Sprintf("text %x", sha256.Sum256([]byte(strings.TrimSpace(text))))
		if r.known[source] {
			continue
		}
		m := domain.Memory{Text: text, Person: person, Description: strings.TrimSpace(file.Description), EventDate: fileDate.FindString(strings.TrimSpace(text))}
		if _, err := time.Parse(time.DateOnly, m.EventDate); err != nil {
			m.EventDate = ""
		}
		if m, err = validMemory(m); err != nil {
			slog.WarnContext(ctx, "text skipped", "file", name, "number", i+1, "err", err)
			continue
		}
		if _, _, err := r.repo.Save(ctx, m, nil, source); err != nil {
			return err
		}
		r.known[source], r.added = true, r.added+1
	}
	r.texts[name] = version
	return nil
}

// owner returns whose files lie in a folder: "Alex/beach.jpg" and "instagram-alex-2024/media/1.jpg" are from Alex, and "Trip with Alex" is not.
func (r *memoryImport) owner(name string) string {
	for _, folder := range strings.Split(filepath.ToSlash(filepath.Dir(name)), "/") {
		for _, p := range r.people {
			if strings.EqualFold(folder, p.DisplayName) || strings.EqualFold(folder, p.Person) {
				return p.Person
			}
		}
		if strings.HasPrefix(strings.ToLower(folder), "instagram") {
			if person := personIn(folder, r.people); person != "" {
				return person
			}
		}
	}
	return ""
}

// personIn returns the person whom a text names, also as in "Alex's notes" or "Alex' Notizen". It is empty when it names nobody or both.
func personIn(text string, people []domain.Profile) (person string) {
	words := func(text string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
	}
	for _, p := range people {
		for _, name := range []string{p.DisplayName, p.Person} {
			name = strings.TrimSpace(words(name))
			if name == "" { // only an emoji, for example, which would be in every text
				continue
			}
			if !strings.Contains(words(text), " "+name+" ") && !strings.Contains(words(text), " "+name+"s ") {
				continue
			}
			if person != "" && person != p.Person {
				return ""
			}
			person = p.Person
		}
	}
	return person
}

// read returns an empty memory for files that are none, and the fingerprint of a new photo.
func (r *memoryImport) read(ctx context.Context, name string, size int64) (domain.Memory, []byte, error) {
	m := domain.Memory{EventDate: fileDate.FindString(filepath.Base(name)), Person: r.owner(name)}
	p, found, foreign := r.instagram.find(name)
	switch {
	case foreign:
		return domain.Memory{}, nil, nil
	case found:
		m.Text, m.EventDate = p.caption, p.date
		if !p.picture { // a video: only the caption is a memory
			if p.caption == "" {
				return domain.Memory{}, nil, nil
			}
			m, err := validMemory(m)
			return m, nil, err
		}
	}
	if isHEIC(name) {
		return domain.Memory{}, nil, fmt.Errorf("%w: HEIC photos cannot be read, docs/memories.md says how to convert them", domain.ErrInvalid)
	}
	picture, limit := isPicture(name), int64(maxPhotoFile)
	if !picture {
		if ext := strings.ToLower(filepath.Ext(name)); ext != ".txt" && ext != ".md" {
			return domain.Memory{}, nil, nil
		}
		limit = maxMemoryFile
	}
	if size > limit {
		return domain.Memory{}, nil, fmt.Errorf("%w: the file has %d bytes, the limit is %d", domain.ErrInvalid, size, limit)
	}
	describe := picture && letters(m.Text) < shortCaption
	if describe && r.busy {
		return domain.Memory{}, nil, domain.ErrUnavailable
	}
	data, err := os.ReadFile(filepath.Join(r.dir, name)) //nolint:gosec // our own directory listing
	if err != nil {
		return domain.Memory{}, nil, err
	}
	if !picture {
		m.Text = string(data)
		m, err = validMemory(m)
		return m, nil, err
	}
	r.asked = describe
	return r.look(ctx, m, data, describe, false)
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
