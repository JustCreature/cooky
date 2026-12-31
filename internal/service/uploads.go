package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/repo"
)

const (
	thumbnail  = 600            // pixels, enough for every place that shows a product
	keepUnused = 24 * time.Hour // a form that shows a new picture may still be open
)

var uploadName = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)

// Uploads keeps small copies of pictures on disk. Photos of products also have a large one, on which people can read the label: "x-large.jpg" belongs to "x.jpg".
type Uploads struct {
	dir    string
	system *repo.System
	now    func() time.Time
}

// NewUploads returns an Uploads service that writes to dir.
func NewUploads(dir string, system *repo.System, now func() time.Time) *Uploads {
	return &Uploads{dir: dir, system: system, now: now}
}

// Run removes unused pictures at the start and then once a day until ctx ends. They are left over
// when someone scans a product or takes a picture and then does not save the form.
func (s *Uploads) Run(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if err := s.RemoveUnused(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "cleaning up pictures failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RemoveUnused deletes the pictures that nothing refers to and that are older than a day.
func (s *Uploads) RemoveUnused(ctx context.Context) error {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list pictures: %w", err)
	}
	used, err := s.system.PicturesInUse(ctx)
	if err != nil {
		return err
	}
	if len(used) == 0 { // more likely a new or lost database than a kitchen without pictures
		return nil
	}
	for _, file := range files {
		info, err := file.Info()
		if err != nil || slices.Contains(used, strings.Replace(file.Name(), "-large", "", 1)) || s.now().Sub(info.ModTime()) < keepUnused {
			continue
		}
		s.remove(ctx, file.Name())
	}
	return nil
}

// Save shrinks a picture, stores it and returns its name.
func (s *Uploads) Save(data []byte) (string, error) {
	img, err := images.DecodePhoto(data)
	if err != nil {
		return "", err
	}
	return s.saveImage(img)
}

// SavePhoto stores a photo of a product in both sizes and returns its name.
func (s *Uploads) SavePhoto(data []byte) (string, error) {
	img, err := images.DecodePhoto(data)
	if err != nil {
		return "", err
	}
	return s.savePhoto(img)
}

func (s *Uploads) savePhoto(img image.Image) (string, error) {
	name, err := s.saveImage(img)
	if size := img.Bounds().Size(); err != nil || max(size.X, size.Y) <= thumbnail {
		return name, err
	}
	large, err := images.JPEG(img, readable)
	if err != nil {
		return "", err
	}
	return name, s.write(largeOf(name), large)
}

func (s *Uploads) saveImage(img image.Image) (string, error) {
	small, err := images.JPEG(img, thumbnail)
	if err != nil {
		return "", err
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id) // never fails
	name := hex.EncodeToString(id) + ".jpg"
	return name, s.write(name, small)
}

func (s *Uploads) write(name string, data []byte) error {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return fmt.Errorf("create upload directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, name), data, 0o600); err != nil { //nolint:gosec // a random name, or one that Open has checked
		return fmt.Errorf("save picture: %w", err)
	}
	return nil
}

func largeOf(name string) string { return strings.TrimSuffix(name, ".jpg") + "-large.jpg" }

func (s *Uploads) has(name string) bool {
	_, err := os.Stat(filepath.Join(s.dir, name))
	return err == nil
}

// fingerprint says what a stored picture looks like.
func (s *Uploads) fingerprint(name string) ([]byte, error) {
	small, err := s.Open(name, false)
	if err != nil {
		return nil, err
	}
	img, err := images.Decode(small.Data)
	if err != nil {
		return nil, err
	}
	return images.Fingerprint(img), nil
}

// enlarge gives a picture that has only a small copy the large one of another copy of the same photo.
func (s *Uploads) enlarge(name, from string) error {
	if s.has(largeOf(name)) || !s.has(largeOf(from)) {
		return nil
	}
	large, err := s.Open(from, true)
	if err != nil {
		return err
	}
	return s.write(largeOf(name), large.Data)
}

// Open returns a stored picture, or its large copy.
func (s *Uploads) Open(name string, large bool) (domain.Image, error) {
	if !uploadName.MatchString(name) {
		return domain.Image{}, domain.ErrNotFound
	}
	if large {
		name = largeOf(name)
	}
	data, err := os.ReadFile(filepath.Join(s.dir, name)) //nolint:gosec // the name was checked above
	if errors.Is(err, fs.ErrNotExist) {
		return domain.Image{}, domain.ErrNotFound
	}
	return domain.Image{ContentType: "image/jpeg", Data: data}, err
}

// Remove deletes a picture, unless something still refers to it: a photo can belong to several products.
func (s *Uploads) Remove(ctx context.Context, name string) {
	if !uploadName.MatchString(name) {
		return
	}
	used, err := s.system.PicturesInUse(ctx)
	if err != nil { // RemoveUnused does it later
		slog.WarnContext(ctx, "remove picture", "err", err)
		return
	}
	if !slices.Contains(used, name) {
		s.remove(ctx, name)
		s.remove(ctx, largeOf(name))
	}
}

func (s *Uploads) remove(ctx context.Context, name string) {
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.WarnContext(ctx, "remove picture", "err", err)
	}
}
