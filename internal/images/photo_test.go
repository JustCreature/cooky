package images

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"
)

// Every orientation note must bring the marked corner back to the top left.
func TestTurned(t *testing.T) {
	const w, h = 3, 2
	for orientation, corner := range map[int]image.Point{
		2: {w - 1, 0}, 3: {w - 1, h - 1}, 4: {0, h - 1}, 5: {0, 0}, 6: {0, h - 1}, 7: {w - 1, h - 1}, 8: {w - 1, 0},
	} {
		img := image.NewGray(image.Rect(0, 0, w, h))
		img.SetGray(corner.X, corner.Y, color.Gray{Y: 255})
		upright := &turned{img, orientation}
		want := image.Pt(w, h)
		if orientation >= 5 {
			want = image.Pt(h, w)
		}
		if got := upright.Bounds().Size(); got != want {
			t.Errorf("orientation %d: size %v, want %v", orientation, got, want)
		}
		if r, _, _, _ := upright.At(0, 0).RGBA(); r == 0 {
			t.Errorf("orientation %d: the marked corner is not at the top left", orientation)
		}
	}
}

// The smallest EXIF block with the rotation of a phone held upright and the time.
func TestDecodePhotoReadsCameraNotes(t *testing.T) {
	var tiff bytes.Buffer
	write := func(values ...any) {
		for _, v := range values {
			if err := binary.Write(&tiff, binary.LittleEndian, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	const taken = "2018:06:01 12:30:00\x00"
	write([]byte("II*\x00"), uint32(8), uint16(2))
	write(uint16(0x0112), uint16(3), uint32(1), uint32(6))                   // orientation
	write(uint16(0x0132), uint16(2), uint32(len(taken)), uint32(8+2+2*12+4)) // where the time follows
	write(uint32(0), []byte(taken))

	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, image.NewGray(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	block := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	data := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(block) + 2)}, block...)
	data = append(data, plain.Bytes()[2:]...)

	photo, err := DecodePhoto(data)
	if err != nil {
		t.Fatal(err)
	}
	if photo.Taken.Format(time.DateOnly) != "2018-06-01" || photo.Bounds().Size() != image.Pt(30, 40) {
		t.Errorf("taken %v, size %v", photo.Taken, photo.Bounds().Size())
	}
}
