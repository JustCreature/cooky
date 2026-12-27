package images

import (
	"bytes"
	"image"
	"image/color"
	"time"

	"github.com/rwcarlsen/goexif/exif"
)

// Photo is a picture as people see it, together with the moment it was taken.
type Photo struct {
	image.Image
	Taken time.Time // zero when the camera did not save it
}

// DecodePhoto reads a picture and turns it upright. Cameras save the rotation only as a note.
func DecodePhoto(data []byte) (Photo, error) {
	img, err := Decode(data)
	if err != nil {
		return Photo{}, err
	}
	photo := Photo{Image: img}
	info, err := exif.Decode(bytes.NewReader(data))
	if err != nil {
		return photo, nil // most edited or forwarded pictures have no such notes
	}
	if taken, err := info.DateTime(); err == nil && taken.Year() > 1900 {
		photo.Taken = taken
	}
	if tag, err := info.Get(exif.Orientation); err == nil {
		if orientation, err := tag.Int(0); err == nil && orientation > 1 && orientation <= 8 {
			photo.Image = &turned{img, orientation}
		}
	}
	return photo, nil
}

// plain returns the picture inside a Photo. The image packages handle the types that they know several times faster than others.
func plain(img image.Image) image.Image {
	if p, ok := img.(Photo); ok {
		return p.Image
	}
	return img
}

// turned shows a picture in one of the eight EXIF orientations without copying it.
type turned struct {
	image.Image
	orientation int
}

func (t *turned) Bounds() image.Rectangle {
	size := t.Image.Bounds().Size()
	if t.orientation >= 5 { // lying on its side
		size.X, size.Y = size.Y, size.X
	}
	return image.Rectangle{Max: size}
}

func (t *turned) At(x, y int) color.Color {
	b := t.Image.Bounds()
	w, h := b.Dx()-1, b.Dy()-1
	switch t.orientation {
	case 2:
		x = w - x
	case 3:
		x, y = w-x, h-y
	case 4:
		y = h - y
	case 5:
		x, y = y, x
	case 6:
		x, y = y, h-x
	case 7:
		x, y = w-y, h-x
	case 8:
		x, y = w-y, x
	}
	return t.Image.At(b.Min.X+x, b.Min.Y+y)
}
