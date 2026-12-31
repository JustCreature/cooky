package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/images"
)

// Photos returns all photos of a product, the oldest first.
func (s *Fridge) Photos(ctx context.Context, id int64) ([]domain.ProductPhoto, error) {
	if _, err := s.products.Get(ctx, id); err != nil {
		return nil, err
	}
	photos, err := s.products.Photos(ctx, id)
	for i, p := range photos {
		photos[i].HasLarge = s.uploads.has(largeOf(p.Name))
	}
	return photos, err
}

// AddPhoto stores a photo that shows this product, and returns it. It only becomes the main picture when there is none.
func (s *Fridge) AddPhoto(ctx context.Context, id int64, photo []byte) (domain.ProductPhoto, error) {
	if _, err := s.products.Get(ctx, id); err != nil {
		return domain.ProductPhoto{}, err
	}
	name, err := s.uploads.SavePhoto(photo)
	if err != nil {
		return domain.ProductPhoto{}, err
	}
	kept, err := s.keepPhoto(ctx, id, domain.PhotoOfSide, name)
	if s.changed(err) != nil {
		s.uploads.Remove(ctx, name)
		return domain.ProductPhoto{}, err
	}
	photos, err := s.Photos(ctx, id)
	if err != nil {
		return domain.ProductPhoto{}, err
	}
	return findPhoto(photos, func(p domain.ProductPhoto) bool { return p.Name == kept })
}

// SetMainPhoto lets a person choose the picture that the fridge shows.
func (s *Fridge) SetMainPhoto(ctx context.Context, id, photoID int64) error {
	photo, err := s.photo(ctx, id, photoID)
	if err != nil {
		return err
	}
	return s.changed(s.products.SetMainPhoto(ctx, id, photo.Name))
}

// DeletePhoto removes a photo of a product.
func (s *Fridge) DeletePhoto(ctx context.Context, id, photoID int64) error {
	photo, err := s.photo(ctx, id, photoID)
	if err != nil {
		return err
	}
	if err := s.changed(s.products.DeletePhoto(ctx, id, photo.Name)); err != nil {
		return err
	}
	s.uploads.Remove(ctx, photo.Name)
	return nil
}

func (s *Fridge) photo(ctx context.Context, id, photoID int64) (domain.ProductPhoto, error) {
	photos, err := s.products.Photos(ctx, id)
	if err != nil {
		return domain.ProductPhoto{}, err
	}
	return findPhoto(photos, func(p domain.ProductPhoto) bool { return p.ID == photoID })
}

func findPhoto(photos []domain.ProductPhoto, fits func(domain.ProductPhoto) bool) (domain.ProductPhoto, error) {
	at := slices.IndexFunc(photos, fits)
	if at < 0 {
		return domain.ProductPhoto{}, domain.ErrNotFound
	}
	return photos[at], nil
}

// KeepPhotos adds uploaded photos to a product that was just saved: one of its front, unless that is empty, and any others.
func (s *Fridge) KeepPhotos(ctx context.Context, id int64, front string, others []string) {
	if front == "" && len(others) == 0 {
		return
	}
	s.keepPhotos(ctx, id, domain.PhotoOfFront, front)
	s.keepPhotos(ctx, id, domain.PhotoOfSide, others...)
	s.hub.Publish(TopicFridge)
}

// keepPhotos adds uploaded photos to a product. A product without a photo is better than none, so nothing fails because of them.
func (s *Fridge) keepPhotos(ctx context.Context, id int64, fit domain.PhotoFit, names ...string) {
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, err := s.keepPhoto(ctx, id, fit, name); err != nil {
			slog.WarnContext(ctx, "keeping a photo of a product failed", "product", id, "err", err)
		}
	}
}

// keepPhoto adds an uploaded photo to a product and returns its name, which is another one when the product has the same photo already.
func (s *Fridge) keepPhoto(ctx context.Context, id int64, fit domain.PhotoFit, name string) (string, error) {
	s.pictures.Lock()
	defer s.pictures.Unlock()
	photos, err := s.products.Photos(ctx, id)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(photos, func(p domain.ProductPhoto) bool { return p.Name == name }) {
		return name, s.products.AddPhoto(ctx, id, name, nil, fit)
	}
	fingerprint, err := s.uploads.fingerprint(name)
	if errors.Is(err, domain.ErrNotFound) {
		return "", fmt.Errorf("%w: this photo was not uploaded", domain.ErrInvalid)
	}
	if err != nil {
		return "", err
	}
	for _, p := range photos {
		if p.Fingerprint == nil { // it is older than this table
			if p.Fingerprint, err = s.uploads.fingerprint(p.Name); err != nil {
				slog.WarnContext(ctx, "a photo of a product cannot be read", "product", id, "photo", p.Name, "err", err)
				continue
			}
			if err := s.products.SetFingerprint(ctx, p.ID, p.Fingerprint); err != nil {
				return "", err
			}
		}
		if images.Same(p.Fingerprint, fingerprint) || bytes.Equal(p.Fingerprint, fingerprint) {
			if err := s.uploads.enlarge(p.Name, name); err != nil {
				return "", err
			}
			s.uploads.Remove(ctx, name)
			return p.Name, s.products.AddPhoto(ctx, id, p.Name, nil, fit)
		}
	}
	return name, s.products.AddPhoto(ctx, id, name, fingerprint, fit)
}
