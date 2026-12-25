package images

import (
	"image"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
)

// Barcode returns the digits of an EAN or UPC barcode, or an empty string when there is none.
func Barcode(img image.Image) string {
	bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return ""
	}
	hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	result, err := oned.NewMultiFormatUPCEANReader(hints).Decode(bitmap, hints)
	if err != nil {
		return ""
	}
	return result.GetText()
}
