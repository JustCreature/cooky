package images

import (
	"image"
	"image/color"
)

// samples is how many points per side are enough to judge a picture.
const samples = 48

// Tone says how colourful and how bright a picture is on average, both from 0 to 1. Black-and-white photos have no colour.
func Tone(img image.Image) (colour, light float64) {
	img = plain(img)
	b := img.Bounds()
	for i := range samples * samples {
		x, y := b.Min.X+(2*(i%samples)+1)*b.Dx()/(2*samples), b.Min.Y+(2*(i/samples)+1)*b.Dy()/(2*samples)
		c, _ := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
		colour += float64(max(c.R, c.G, c.B)-min(c.R, c.G, c.B)) / 255
		light += (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)) / 255
	}
	return colour / (samples * samples), light / (samples * samples)
}
