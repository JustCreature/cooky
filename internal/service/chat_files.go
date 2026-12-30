package service

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/images"
	"github.com/JustCreature/cooky/internal/journal"
)

// fileNote tells the assistant about an attached photo or video.
type fileNote struct {
	Number  int          `json:"number"` // in the order of the attachments
	Kind    string       `json:"kind"`   // photo or video
	At      string       `json:"at"`
	Text    string       `json:"text,omitempty"`
	Barcode string       `json:"barcode,omitempty"`
	Product *fileProduct `json:"product,omitempty"`
}

// fileProduct is what the fridge or Open Food Facts knows about a barcode on a photo.
type fileProduct struct {
	ProductID int64  `json:"product_id,omitempty"`
	Name      string `json:"name"`
	*domain.Origin
	Per100  *domain.Macros `json:"per_100g,omitempty"`
	Unit    string         `json:"default_unit,omitempty"`
	Package *float64       `json:"whole_package,omitempty"` // in this unit
	Pieces  *float64       `json:"pieces_per_package,omitempty"`
}

// attach turns files into what Gemini can see. Photos become smaller, but stay large enough to read small print. It also returns
// the decoded photos, with nil for each video.
func attach(files []domain.ChatFile) ([]gemini.Attachment, []image.Image, error) {
	attachments, photos := make([]gemini.Attachment, 0, len(files)), make([]image.Image, len(files))
	size := 0
	for i, f := range files {
		a := gemini.Attachment{MIME: f.MIME, Data: f.Data}
		if !f.IsVideo() {
			photo, err := images.DecodePhoto(f.Data)
			if err != nil {
				return nil, nil, err
			}
			if a.Data, err = images.JPEG(photo, readable); err != nil {
				return nil, nil, err
			}
			a.MIME, photos[i] = "image/jpeg", photo
		}
		size += len(a.Data)
		attachments = append(attachments, a)
	}
	if size > gemini.MaxAttachment {
		return nil, nil, fmt.Errorf("%w: this is too much to look at, I can watch videos up to %d MB", domain.ErrInvalid, gemini.MaxAttachment>>20)
	}
	return attachments, photos, nil
}

// describe reads the barcodes on photos and looks them up, because that is more reliable than what Gemini sees.
func (s *Operator) describe(ctx context.Context, files []domain.ChatFile, photos []image.Image) []fileNote {
	notes := make([]fileNote, 0, len(files))
	for i, f := range files {
		note := fileNote{Number: i + 1, Kind: "photo", At: f.At.In(s.zone).Format(minutes), Text: f.Text}
		if f.IsVideo() {
			note.Kind = "video"
		} else {
			note.Barcode = images.Barcode(photos[i])
			journal.Write(ctx, journal.Seen, "photo", journal.Photo(ctx, f.Data), "barcode", note.Barcode)
		}
		if note.Barcode != "" {
			note.Product = s.product(ctx, note.Barcode)
		}
		notes = append(notes, note)
	}
	return notes
}

func (s *Operator) product(ctx context.Context, barcode string) *fileProduct {
	found, err := s.scanner.Barcode(ctx, barcode)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			slog.WarnContext(ctx, "product lookup failed, Gemini only sees the photo", "err", err)
		}
		return nil
	}
	product := &fileProduct{ProductID: found.ProductID, Name: found.Draft.Name, Unit: found.Draft.DefaultUnit, Package: found.Draft.Package, Pieces: found.Draft.Pieces}
	if found.ProductID == 0 {
		s.scanner.uploads.Remove(ctx, found.Draft.Image) // nobody has bought it
	}
	if found.Source != domain.SourceShopping {
		per100 := found.Draft.In(100)
		product.Per100, product.Origin = &per100, &found.Origin
	}
	return product
}
