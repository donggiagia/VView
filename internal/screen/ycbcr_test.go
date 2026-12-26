package screen

import (
	"image"
	"image/color"
	"testing"
)

func TestToYCbCrMatchesStandard(t *testing.T) {
	levels := []uint8{0, 1, 63, 128, 200, 254, 255}
	for _, size := range []image.Point{{X: 5, Y: 3}, {X: 1, Y: 1}, {X: 16, Y: 16}} {
		img := image.NewRGBA(image.Rect(0, 0, size.X+3, size.Y+2))
		r := image.Rect(3, 2, size.X+3, size.Y+2)
		for _, a := range levels {
			for _, b := range levels {
				for _, c := range levels {
					for i := 0; i < len(img.Pix); i += 4 {
						img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = a, b, c, 255
					}
					got := toYCbCr(img, r)
					y, cb, cr := color.RGBToYCbCr(a, b, c)
					p := got.YCbCrAt(size.X-1, size.Y-1)
					near := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 1 }
					if !near(p.Y, y) || !near(p.Cb, cb) || !near(p.Cr, cr) {
						t.Fatalf("%d,%d,%d: got %v want %v", a, b, c, p, color.YCbCr{Y: y, Cb: cb, Cr: cr})
					}
				}
			}
		}
	}
}
