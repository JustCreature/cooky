package images

import (
	"image"
	"image/color"
	"math"
)

const (
	cells  = 16    // a fingerprint has as many rows and columns
	points = 8     // of a cell, in each direction
	alike  = 0.985 // 37 photos: copies had at least 0.993, different ones at most 0.942
	flat   = 6     // a picture with less contrast looks like any other one, for example a photo of a white wall
)

// Fingerprint describes what a picture looks like, so that Same recognises a copy with another size or quality. It only looks at the square in the
// middle, because that is what is left when Instagram has cropped a photo.
func Fingerprint(img image.Image) []byte {
	img = plain(img)
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	left, top := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	fingerprint := make([]byte, cells*cells)
	for i := range fingerprint {
		sum := 0
		for p := range points * points {
			x, y := i%cells*points+p%points, i/cells*points+p/points
			gray, _ := color.GrayModel.Convert(img.At(left+(2*x+1)*side/(2*cells*points), top+(2*y+1)*side/(2*cells*points))).(color.Gray)
			sum += int(gray.Y)
		}
		fingerprint[i] = byte(sum / (points * points)) //nolint:gosec // the average of bytes
	}
	return fingerprint
}

// Same reports whether two fingerprints belong to the same photo. A lighter or darker copy is still the same.
func Same(a, b []byte) bool { return similarity(a, b) >= alike }

// similarity is the correlation of the brightness: 1 for the same picture, and about 0 for two that have nothing in common.
func similarity(a, b []byte) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	n := float64(len(a))
	var sumA, sumB float64
	for i := range a {
		sumA, sumB = sumA+float64(a[i]), sumB+float64(b[i])
	}
	var both, varA, varB float64
	for i := range a {
		x, y := float64(a[i])-sumA/n, float64(b[i])-sumB/n
		both, varA, varB = both+x*y, varA+x*x, varB+y*y
	}
	if min(varA, varB) < flat*flat*n {
		return 0
	}
	return both / math.Sqrt(varA*varB)
}
