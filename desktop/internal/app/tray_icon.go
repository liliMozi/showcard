package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// buildTrayIconPNG generates a crisp 32x32 monochrome template PNG icon for macOS/Windows/Linux trays.
func buildTrayIconPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	ink := color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	drawRectBorder := func(x0, y0, x1, y1, thickness int) {
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				if x-x0 < thickness || x1-x < thickness || y-y0 < thickness || y1-y < thickness {
					img.SetNRGBA(x, y, ink)
				}
			}
		}
	}
	// Layered two-card silhouette
	drawRectBorder(4, 7, 23, 25, 2)
	drawRectBorder(10, 4, 28, 21, 2)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
