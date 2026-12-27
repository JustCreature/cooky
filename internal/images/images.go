// Package images reads photos and makes them small enough for the kitchen iPad.
package images

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // registers the decoder

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the decoder

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	maxPixels = 50_000_000 // refuse pictures that would eat all memory of a Raspberry Pi
	quality   = 82
)

// Decode reads a JPEG, PNG or WebP picture.
func Decode(data []byte) (image.Image, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: this is not a JPEG, PNG or WebP picture", domain.ErrInvalid)
	}
	if size.Width <= 0 || size.Height <= 0 {
		return nil, fmt.Errorf("%w: the picture is empty", domain.ErrInvalid)
	}
	if int64(size.Width)*int64(size.Height) > maxPixels { // int has 32 bits on a 32-bit Raspberry Pi OS
		return nil, fmt.Errorf("%w: the picture is too large", domain.ErrInvalid)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: the picture is damaged", domain.ErrInvalid)
	}
	return img, nil
}

// JPEG encodes a picture so that no side is longer than limit pixels.
func JPEG(img image.Image, limit int) ([]byte, error) {
	img = plain(img)
	size := img.Bounds().Size()
	if longest := max(size.X, size.Y); longest > limit {
		small := image.NewRGBA(image.Rect(0, 0, max(1, size.X*limit/longest), max(1, size.Y*limit/longest)))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = small
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encode picture: %w", err)
	}
	return out.Bytes(), nil
}
