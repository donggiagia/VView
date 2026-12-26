// Command icon draws VView's icon: two overlapping V's on a screen.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
)

type pt struct{ x, y float64 }

func inside(p pt, poly []pt) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
			in = !in
		}
	}
	return in
}

func rounded(p pt, r float64) bool {
	if p.x < 0 || p.y < 0 || p.x > 1 || p.y > 1 {
		return false
	}
	cx, cy := min(max(p.x, r), 1-r), min(max(p.y, r), 1-r)
	return (p.x-cx)*(p.x-cx)+(p.y-cy)*(p.y-cy) <= r*r
}

func vee(dx float64) []pt {
	return []pt{{.13 + dx, .24}, {.27 + dx, .24}, {.39 + dx, .60}, {.51 + dx, .24}, {.65 + dx, .24}, {.46 + dx, .78}, {.32 + dx, .78}}
}

func draw(n int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	back, front := vee(.22), vee(0)
	const ss = 8
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a float64
			for i := 0; i < ss*ss; i++ {
				p := pt{(float64(x) + (float64(i%ss)+.5)/ss) / float64(n), (float64(y) + (float64(i/ss)+.5)/ss) / float64(n)}
				if !rounded(p, .2) {
					continue
				}
				c := color.NRGBA{11, 79, 108, 255}
				if inside(p, back) {
					c = color.NRGBA{72, 169, 196, 255}
				}
				if inside(p, front) {
					c = color.NRGBA{255, 255, 255, 255}
				}
				r, g, b, a = r+float64(c.R), g+float64(c.G), b+float64(c.B), a+1
			}
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(255 * a / (ss * ss))})
			}
		}
	}
	return img
}

func bmp(img *image.NRGBA) []byte {
	n := img.Rect.Dx()
	mask := (n + 31) / 32 * 4 * n
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint32{40, uint32(n), uint32(2 * n), 1 | 32<<16, 0, uint32(4*n*n + mask), 0, 0, 0, 0})
	for y := n - 1; y >= 0; y-- {
		for x := 0; x < n; x++ {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	b.Write(make([]byte, mask))
	return b.Bytes()
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	var p bytes.Buffer
	check(png.Encode(&p, draw(256)))
	check(os.WriteFile("winres/icon.png", p.Bytes(), 0o644))
	sizes := []int{16, 20, 24, 32, 48}
	var head, body bytes.Buffer
	binary.Write(&head, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		d := bmp(draw(n))
		head.Write([]byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0})
		binary.Write(&head, binary.LittleEndian, []uint32{uint32(len(d)), uint32(6 + 16*len(sizes) + body.Len())})
		body.Write(d)
	}
	check(os.WriteFile("internal/ui/icon.ico", append(head.Bytes(), body.Bytes()...), 0o644))
}
