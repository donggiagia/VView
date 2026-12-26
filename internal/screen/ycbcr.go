package screen

import "image"

// toYCbCr converts part of a picture to 4:2:0. It is several times faster
// than letting image/jpeg do it pixel by pixel, and this is the hottest
// loop in the program.
func toYCbCr(img *image.RGBA, r image.Rectangle) *image.YCbCr {
	w, h := r.Dx(), r.Dy()
	out := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for y := 0; y < h; y += 2 {
		o0 := img.PixOffset(r.Min.X, r.Min.Y+y)
		o1 := o0
		y0 := out.Y[y*out.YStride:][:w]
		y1 := y0
		if y+1 < h {
			o1 += img.Stride
			y1 = out.Y[(y+1)*out.YStride:][:w]
		}
		p0, p1 := img.Pix[o0:][:w*4], img.Pix[o1:][:w*4]
		c := y / 2 * out.CStride
		cb, cr := out.Cb[c:][:(w+1)/2], out.Cr[c:][:(w+1)/2]
		for x := 0; x < w; x += 2 {
			a := x * 4
			b := a
			if x+1 < w {
				b += 4
			}
			r0, g0, b0 := int32(p0[a]), int32(p0[a+1]), int32(p0[a+2])
			r1, g1, b1 := int32(p0[b]), int32(p0[b+1]), int32(p0[b+2])
			r2, g2, b2 := int32(p1[a]), int32(p1[a+1]), int32(p1[a+2])
			r3, g3, b3 := int32(p1[b]), int32(p1[b+1]), int32(p1[b+2])
			y1[x] = luma(r2, g2, b2)
			y0[x] = luma(r0, g0, b0)
			if x+1 < w {
				y1[x+1] = luma(r3, g3, b3)
				y0[x+1] = luma(r1, g1, b1)
			}
			rs, gs, bs := r0+r1+r2+r3, g0+g1+g2+g3, b0+b1+b2+b3
			// The coefficients sum to zero and each channel to at most half
			// scale, so the result is always within 0..255.
			cb[x/2] = uint8((-11056*rs - 21712*gs + 32768*bs + 257<<17 - 1) >> 18)
			cr[x/2] = uint8((32768*rs - 27440*gs - 5328*bs + 257<<17 - 1) >> 18)
		}
	}
	return out
}

func luma(r, g, b int32) uint8 { return uint8((19595*r + 38470*g + 7471*b + 1<<15) >> 16) }
