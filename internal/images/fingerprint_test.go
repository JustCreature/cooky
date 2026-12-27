package images

import (
	"image"
	"image/color"
	"testing"
)

func TestSame(t *testing.T) {
	// A picture with a hill of light, so many percent from the left, on a dark or a light day.
	hill := func(width, height, at, day int) []byte {
		img := image.NewGray(image.Rect(0, 0, width, height))
		for y := range height {
			for x := range width {
				far := (100*(2*x-width)/height+100-2*at)*(100*(2*x-width)/height+100-2*at)/100 + y*100/height
				img.SetGray(x, y, color.Gray{Y: byte(day + max(0, 100-far))}) //nolint:gosec // below 256
			}
		}
		return Fingerprint(img)
	}
	photo := hill(1600, 1200, 50, 20)
	for name, c := range map[string]struct {
		copied []byte
		want   bool
	}{
		"smaller": {hill(400, 300, 50, 20), true}, "cropped to a square": {hill(900, 900, 50, 20), true}, "lighter": {hill(1600, 1200, 50, 120), true},
		"something else": {hill(1600, 1200, 25, 20), false}, "nothing": {nil, false},
	} {
		if got := Same(photo, c.copied); got != c.want {
			t.Errorf("%s = %v, similarity %.3f", name, got, similarity(photo, c.copied))
		}
	}
	wall := Fingerprint(image.NewGray(image.Rect(0, 0, 100, 100)))
	if Same(wall, wall) {
		t.Error("two photos of a white wall are the same, but nobody can tell")
	}
}
