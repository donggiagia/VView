package screen

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"runtime"
	"sync"
)

const (
	tile = 64
	// maxRectH keeps rectangles short so they compress in parallel.
	maxRectH = 2 * tile
	// FineQuality is used once the picture has settled.
	FineQuality = 90
	maxDim      = 16384
)

// Rect is one changed area as a JPEG.
type Rect struct {
	X, Y, W, H int
	JPEG       []byte
}

// Frame is a set of changes to a W×H picture.
type Frame struct {
	Seq   uint32
	W, H  int
	Rects []Rect
}

// Encoder turns successive pictures into Frames.
type Encoder struct {
	seq   uint32
	prev  *image.RGBA
	dirty []bool // tiles that changed in this picture
	rough []bool // tiles last sent below FineQuality
}

// NewEncoder returns an encoder whose first frame is a full picture.
func NewEncoder() *Encoder { return &Encoder{} }

// Reset makes the next frame a full picture.
func (e *Encoder) Reset() { e.prev = nil }

// Encode returns the changes since the last call; ok is false if none.
func (e *Encoder) Encode(img *image.RGBA, quality int) (f Frame, ok bool, err error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tw, th := (w+tile-1)/tile, (h+tile-1)/tile
	full := e.prev == nil || e.prev.Rect.Dx() != w || e.prev.Rect.Dy() != h
	if full {
		e.prev = image.NewRGBA(image.Rect(0, 0, w, h))
		e.dirty, e.rough = make([]bool, tw*th), make([]bool, tw*th)
	}
	any := false
	for ty := 0; ty < th; ty++ {
		for tx := 0; tx < tw; tx++ {
			i := ty*tw + tx
			d := full || !sameTile(img, e.prev, tx, ty)
			e.dirty[i] = d
			if d {
				any = true
				e.rough[i] = quality < FineQuality
			}
		}
	}
	if !any {
		return Frame{}, false, nil
	}
	f, err = e.build(img, e.dirty, tw, th, quality)
	if err != nil {
		return Frame{}, false, err
	}
	e.keep(img, tw, th)
	return f, true, nil
}

// Refine resends, in high quality, areas that were sent roughly. It works
// from the last encoded picture.
func (e *Encoder) Refine() (f Frame, ok bool, err error) {
	if e.prev == nil {
		return Frame{}, false, nil
	}
	any := false
	for _, r := range e.rough {
		any = any || r
	}
	if !any {
		return Frame{}, false, nil
	}
	tw, th := (e.prev.Rect.Dx()+tile-1)/tile, (e.prev.Rect.Dy()+tile-1)/tile
	f, err = e.build(e.prev, e.rough, tw, th, FineQuality)
	if err != nil {
		return Frame{}, false, err
	}
	clear(e.rough)
	return f, true, nil
}

func tileBounds(r image.Rectangle, tx, ty int) image.Rectangle {
	return image.Rect(tx*tile, ty*tile, (tx+1)*tile, (ty+1)*tile).Add(r.Min).Intersect(r)
}

func sameTile(a, b *image.RGBA, tx, ty int) bool {
	ra, rb := tileBounds(a.Rect, tx, ty), tileBounds(b.Rect, tx, ty)
	n := ra.Dx() * 4
	for y := 0; y < ra.Dy(); y++ {
		i, j := a.PixOffset(ra.Min.X, ra.Min.Y+y), b.PixOffset(rb.Min.X, rb.Min.Y+y)
		if !bytes.Equal(a.Pix[i:i+n], b.Pix[j:j+n]) {
			return false
		}
	}
	return true
}

func (e *Encoder) keep(img *image.RGBA, tw, th int) {
	for ty := 0; ty < th; ty++ {
		for tx := 0; tx < tw; tx++ {
			if e.dirty[ty*tw+tx] {
				draw.Draw(e.prev, tileBounds(e.prev.Rect, tx, ty), img, tileBounds(img.Rect, tx, ty).Min, draw.Src)
			}
		}
	}
}

// areas joins marked tiles into runs along each row, then stacks equal runs.
func areas(marks []bool, tw, th, w, h int) []image.Rectangle {
	var out []image.Rectangle
	open := map[[2]int]int{} // x-range → index in out, for the row above
	for ty := 0; ty < th; ty++ {
		next := map[[2]int]int{}
		for tx := 0; tx < tw; {
			if !marks[ty*tw+tx] {
				tx++
				continue
			}
			x0 := tx
			for tx < tw && marks[ty*tw+tx] {
				tx++
			}
			key := [2]int{x0, tx}
			y1 := min((ty+1)*tile, h)
			if i, ok := open[key]; ok && y1-out[i].Min.Y <= maxRectH {
				out[i].Max.Y = y1
				next[key] = i
				continue
			}
			out = append(out, image.Rect(x0*tile, ty*tile, min(tx*tile, w), y1))
			next[key] = len(out) - 1
		}
		open = next
	}
	return out
}

func (e *Encoder) build(img *image.RGBA, marks []bool, tw, th, quality int) (Frame, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	rs := areas(marks, tw, th, w, h)
	e.seq++
	f := Frame{Seq: e.seq, W: w, H: h, Rects: make([]Rect, len(rs))}
	errs := make([]error, len(rs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, r := range rs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			var b bytes.Buffer
			errs[i] = jpeg.Encode(&b, toYCbCr(img, r.Add(img.Rect.Min)), &jpeg.Options{Quality: quality})
			f.Rects[i] = Rect{r.Min.X, r.Min.Y, r.Dx(), r.Dy(), b.Bytes()}
		}()
	}
	wg.Wait()
	return f, errors.Join(errs...)
}

// Marshal lays a frame out as: seq u32, w u16, h u16, n u16, then for each
// rectangle x, y, w, h u16, size u32 and the JPEG. All big endian.
func (f Frame) Marshal() []byte {
	n := 10
	for _, r := range f.Rects {
		n += 12 + len(r.JPEG)
	}
	b := make([]byte, 0, n)
	be := binary.BigEndian
	b = be.AppendUint32(b, f.Seq)
	for _, v := range []int{f.W, f.H, len(f.Rects)} {
		b = be.AppendUint16(b, uint16(v))
	}
	for _, r := range f.Rects {
		for _, v := range []int{r.X, r.Y, r.W, r.H} {
			b = be.AppendUint16(b, uint16(v))
		}
		b = be.AppendUint32(b, uint32(len(r.JPEG)))
		b = append(b, r.JPEG...)
	}
	return b
}

// ErrFrame is returned for malformed frames.
var ErrFrame = errors.New("malformed frame")

// ParseFrame is the inverse of Marshal. It checks every length.
func ParseFrame(b []byte) (Frame, error) {
	be := binary.BigEndian
	if len(b) < 10 {
		return Frame{}, ErrFrame
	}
	f := Frame{Seq: be.Uint32(b), W: int(be.Uint16(b[4:])), H: int(be.Uint16(b[6:]))}
	n := int(be.Uint16(b[8:]))
	b = b[10:]
	if f.W == 0 || f.H == 0 || f.W > maxDim || f.H > maxDim {
		return Frame{}, ErrFrame
	}
	for ; n > 0; n-- {
		if len(b) < 12 {
			return Frame{}, ErrFrame
		}
		r := Rect{X: int(be.Uint16(b)), Y: int(be.Uint16(b[2:])), W: int(be.Uint16(b[4:])), H: int(be.Uint16(b[6:]))}
		size := be.Uint32(b[8:])
		b = b[12:]
		if uint64(size) > uint64(len(b)) || r.X+r.W > f.W || r.Y+r.H > f.H {
			return Frame{}, ErrFrame
		}
		r.JPEG, b = b[:size], b[size:]
		f.Rects = append(f.Rects, r)
	}
	if len(b) != 0 {
		return Frame{}, ErrFrame
	}
	return f, nil
}

// Apply paints a frame onto dst, which must be f.W×f.H.
func Apply(dst *image.RGBA, f Frame) error {
	for _, r := range f.Rects {
		img, err := jpeg.Decode(bytes.NewReader(r.JPEG))
		if err != nil {
			return err
		}
		if img.Bounds().Dx() != r.W || img.Bounds().Dy() != r.H {
			return ErrFrame
		}
		draw.Draw(dst, image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H), img, img.Bounds().Min, draw.Src)
	}
	return nil
}
