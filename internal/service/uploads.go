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

// Uploads keeps small copies of pictures on disk.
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
		if err != nil || slices.Contains(used, file.Name()) || s.now().Sub(info.ModTime()) < keepUnused {
			continue
		}
		s.Remove(ctx, file.Name())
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

func (s *Uploads) saveImage(img image.Image) (string, error) {
	small, err := images.JPEG(img, thumbnail)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return "", fmt.Errorf("create upload directory: %w", err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id) // never fails
	name := hex.EncodeToString(id) + ".jpg"
	if err := os.WriteFile(filepath.Join(s.dir, name), small, 0o600); err != nil { //nolint:gosec // random name
		return "", fmt.Errorf("save picture: %w", err)
	}
	return name, nil
}

// Open returns a stored picture.
func (s *Uploads) Open(name string) (domain.Image, error) {
	if !uploadName.MatchString(name) {
		return domain.Image{}, domain.ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(s.dir, name)) //nolint:gosec // the name was checked above
	if errors.Is(err, fs.ErrNotExist) {
		return domain.Image{}, domain.ErrNotFound
	}
	return domain.Image{ContentType: "image/jpeg", Data: data}, err
}

// Remove deletes a picture that nothing refers to any more.
func (s *Uploads) Remove(ctx context.Context, name string) {
	if !uploadName.MatchString(name) {
		return
	}
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.WarnContext(ctx, "remove picture", "err", err)
	}
}
