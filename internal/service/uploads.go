package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/images"
)

const thumbnail = 600 // pixels, enough for every place that shows a product

var uploadName = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)

// Uploads keeps small copies of pictures on disk.
type Uploads struct{ dir string }

// NewUploads returns an Uploads service that writes to dir.
func NewUploads(dir string) *Uploads { return &Uploads{dir: dir} }

// Save shrinks a picture, stores it and returns its name.
func (s *Uploads) Save(data []byte) (string, error) {
	img, err := images.Decode(data)
	if err != nil {
		return "", err
	}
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
	if err := os.WriteFile(filepath.Join(s.dir, name), small, 0o600); err != nil {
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
