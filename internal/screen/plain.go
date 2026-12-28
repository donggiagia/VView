package screen

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync"
)

// Text and windows have few colours. A PNG with a palette then takes a fraction
// of the bytes of a JPEG and is exact, so it need not be sharpened later.

// palette numbers up to 256 colours. Colours are 0xAABBGGRR.
type palette struct {
	colours []uint32
	slot    [1024]uint16 // number+1 of the colour that hashes here
}

func (p *palette) number(c uint32) (n uint8, ok bool) {
	for i := c * 0x9e3779b1 >> 22; ; i = (i + 1) & 1023 {
		switch s := p.slot[i]; {
		case s == 0:
			if len(p.colours) == 256 {
				return 0, false
			}
			p.colours = append(p.colours, c)
			p.slot[i] = uint16(len(p.colours))
			return uint8(len(p.colours) - 1), true
		case p.colours[s-1] == c:
			return uint8(s - 1), true
		}
	}
}

// index gives each pixel its number, if there are few enough colours. out may
// be nil.
func (p *palette) index(m *image.RGBA, r image.Rectangle, out []uint8) bool {
	last, n := uint32(0), uint8(0)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		px := m.Pix[m.PixOffset(r.Min.X, y):][:r.Dx()*4]
		for x := 0; x < len(px); x += 4 {
			c := uint32(px[x]) | uint32(px[x+1])<<8 | uint32(px[x+2])<<16 | 0xff000000
			if c != last {
				var ok bool
				if n, ok = p.number(c); !ok {
					return false
				}
				last = c
			}
			if out != nil {
				out[(y-r.Min.Y)*r.Dx()+x/4] = n
			}
		}
	}
	return true
}

func fewColours(m *image.RGBA, r image.Rectangle) bool {
	var p palette
	return p.index(m, r, nil)
}

// splitPlain adds an area to rs, in as many parts as it takes for each to have
// few enough colours. A single tile of the area must.
func splitPlain(rs []image.Rectangle, m *image.RGBA, r image.Rectangle) []image.Rectangle {
	a, b := r, r
	switch {
	case fewColours(m, r.Add(m.Rect.Min)):
		return append(rs, r)
	case r.Dx() > tile:
		a.Max.X = r.Min.X + (r.Dx()/tile+1)/2*tile
		b.Min.X = a.Max.X
	case r.Dy() > tile:
		a.Max.Y = r.Min.Y + tile
		b.Min.Y = a.Max.Y
	default:
		return append(rs, r)
	}
	if b.Empty() {
		return append(rs, r)
	}
	return splitPlain(splitPlain(rs, m, a), m, b)
}

type pngPool struct{ sync.Pool }

func (p *pngPool) Get() *png.EncoderBuffer  { b, _ := p.Pool.Get().(*png.EncoderBuffer); return b }
func (p *pngPool) Put(b *png.EncoderBuffer) { p.Pool.Put(b) }

var pngs = png.Encoder{CompressionLevel: png.DefaultCompression, BufferPool: &pngPool{}}

// asPNG returns nil if there are too many colours.
func asPNG(m *image.RGBA, r image.Rectangle) []byte {
	var p palette
	out := image.NewPaletted(image.Rect(0, 0, r.Dx(), r.Dy()), nil)
	if !p.index(m, r, out.Pix) {
		return nil
	}
	for _, c := range p.colours {
		out.Palette = append(out.Palette, color.RGBA{uint8(c), uint8(c >> 8), uint8(c >> 16), 255})
	}
	var b bytes.Buffer
	if pngs.Encode(&b, out) != nil {
		return nil
	}
	return b.Bytes()
}
