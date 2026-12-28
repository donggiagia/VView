package screen

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"runtime"
	"slices"
	"sync"
)

const (
	tile = 64
	// Rectangles stay this small so that they compress in parallel and a slow
	// line gets something to show soon.
	maxRectH = 2 * tile
	maxRectW = 10 * tile
	// FineQuality is used once the picture has settled.
	FineQuality = 90
	maxDim      = 16384
	moveSize    = 4
)

// Rect is one changed area: a JPEG or PNG, or with Move set a part of the
// picture as it was before this frame, whose top left corner was at From.
type Rect struct {
	X, Y, W, H int
	Data       []byte
	Move       bool
	From       image.Point
}

// Frame is a set of changes to a W×H picture, made in order.
type Frame struct {
	Seq   uint32
	W, H  int
	Rects []Rect
}

// Encoder turns successive pictures into Frames.
type Encoder struct {
	// Moves says the other side can move parts of its picture, and PNG that it
	// knows that format as well as JPEG.
	Moves, PNG bool

	seq   uint32
	prev  *image.RGBA // what the other side has been sent
	dirty []bool      // tiles that differ from it
	rough []bool      // tiles last sent below FineQuality
	plain []bool      // tiles of few colours, like text
	turn  int         // tile to begin with, so that each gets its turn
	dense float64     // bytes a pixel came to lately
}

// NewEncoder returns an encoder whose first frames make up a full picture.
func NewEncoder() *Encoder { return &Encoder{} }

// Reset has everything sent again.
func (e *Encoder) Reset() { e.prev = nil }

// Encode returns the changes since the last call, ok being false if there are
// none. It stops once the frame has reached budget bytes; more says that
// something was left for the next call, which is better made with a newer
// picture than with an old one that waited.
func (e *Encoder) Encode(img *image.RGBA, quality, budget int) (f Frame, ok, more bool, err error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tw, th := (w+tile-1)/tile, (h+tile-1)/tile
	if e.prev == nil || e.prev.Rect.Dx() != w || e.prev.Rect.Dy() != h {
		e.prev = image.NewRGBA(image.Rect(0, 0, w, h)) // transparent, unlike any screen
		e.dirty, e.rough, e.plain = make([]bool, tw*th), make([]bool, tw*th), make([]bool, tw*th)
		e.turn = 0
	}
	n := e.compare(img, tw, th)
	if n == 0 {
		return Frame{}, false, false, nil
	}
	f = Frame{W: w, H: h}
	if e.Moves && n >= minMoved {
		if f.Rects = e.move(img, tw); len(f.Rects) > 0 {
			n = e.compare(img, tw, th)
		}
	}
	if n > 0 {
		if more, err = e.build(&f, img, e.dirty, tw, th, quality, budget); err != nil {
			return Frame{}, false, false, err
		}
	}
	e.seq++
	f.Seq = e.seq
	return f, true, more, nil
}

// compare marks the tiles that differ from what was sent and counts them.
func (e *Encoder) compare(img *image.RGBA, tw, th int) (n int) {
	for ty := 0; ty < th; ty++ {
		for tx := 0; tx < tw; tx++ {
			d := !sameTile(img, e.prev, tx, ty)
			e.dirty[ty*tw+tx] = d
			if d {
				n++
			}
		}
	}
	return n
}

// Refine resends, in high quality and about budget bytes at a time, areas that
// were sent roughly. It works from what was last sent.
func (e *Encoder) Refine(budget int) (f Frame, ok bool, err error) {
	if e.prev == nil || !slices.Contains(e.rough, true) {
		return Frame{}, false, nil
	}
	f = Frame{W: e.prev.Rect.Dx(), H: e.prev.Rect.Dy()}
	if _, err = e.build(&f, e.prev, e.rough, (f.W+tile-1)/tile, (f.H+tile-1)/tile, FineQuality, budget); err != nil {
		return Frame{}, false, err
	}
	e.seq++
	f.Seq = e.seq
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

// areas joins marked tiles of the same kind into runs along each row, then
// stacks equal runs.
func areas(marks, kind []bool, tw, th, w, h int) []image.Rectangle {
	var out []image.Rectangle
	type run struct {
		from, to int
		kind     bool
	}
	open := map[run]int{} // → index in out, for the row above
	for ty := 0; ty < th; ty++ {
		next := map[run]int{}
		for tx := 0; tx < tw; {
			if !marks[ty*tw+tx] {
				tx++
				continue
			}
			x0, k := tx, kind[ty*tw+tx]
			for tx < tw && marks[ty*tw+tx] && kind[ty*tw+tx] == k && (tx-x0)*tile < maxRectW {
				tx++
			}
			key := run{x0, tx, k}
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

// build adds the marked tiles to a frame until it holds budget bytes, and
// notes them as sent. It reports whether some were left out.
func (e *Encoder) build(f *Frame, img *image.RGBA, marks []bool, tw, th, quality, budget int) (more bool, err error) {
	for i, m := range marks {
		e.plain[i] = m && e.PNG && fewColours(img, tileBounds(img.Rect, i%tw, i/tw))
	}
	var rs []image.Rectangle
	for _, r := range areas(marks, e.plain, tw, th, f.W, f.H) {
		if e.plain[r.Min.Y/tile*tw+r.Min.X/tile] {
			rs = splitPlain(rs, img, r)
		} else {
			rs = append(rs, r)
		}
	}
	// Go on where the last frame stopped.
	at := slices.IndexFunc(rs, func(r image.Rectangle) bool { return r.Min.Y/tile*tw+r.Min.X/tile >= e.turn })
	if at > 0 {
		rs = append(slices.Clone(rs[at:]), rs[:at]...)
	}
	size, cpus := 0, runtime.NumCPU()
	for len(rs) > 0 && size < budget {
		n, area := 0, 0
		for n < len(rs) && n < cpus && (n == 0 || size+int(float64(area)*e.dense) < budget) {
			area += rs[n].Dx() * rs[n].Dy()
			n++
		}
		out, fine, errs := make([]Rect, n), make([]bool, n), make([]error, n)
		var wg sync.WaitGroup
		for i, r := range rs[:n] {
			wg.Go(func() {
				out[i] = Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}
				from := r.Add(img.Rect.Min)
				if e.plain[r.Min.Y/tile*tw+r.Min.X/tile] {
					out[i].Data = asPNG(img, from)
				}
				if s := len(out[i].Data); s > 0 && s < r.Dx()*r.Dy()/24 {
					fine[i] = true // no JPEG is likely to be smaller
					return
				}
				var b bytes.Buffer
				errs[i] = jpeg.Encode(&b, toYCbCr(img, from), &jpeg.Options{Quality: quality})
				if s := len(out[i].Data); s > 0 && s < b.Len()*3/2 {
					fine[i] = true // exact, which is worth something
					return
				}
				out[i].Data, fine[i] = b.Bytes(), quality >= FineQuality
			})
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return false, err
		}
		was := size
		for i, r := range rs[:n] {
			size += len(out[i].Data)
			if img != e.prev {
				draw.Draw(e.prev, r, img, r.Min.Add(img.Rect.Min), draw.Src)
			}
			for ty := r.Min.Y / tile; ty*tile < r.Max.Y; ty++ {
				for tx := r.Min.X / tile; tx*tile < r.Max.X; tx++ {
					e.rough[ty*tw+tx] = !fine[i]
				}
			}
		}
		e.dense = float64(size-was) / float64(area)
		f.Rects = append(f.Rects, out...)
		rs = rs[n:]
	}
	e.turn = 0
	if len(rs) > 0 {
		e.turn = rs[0].Min.Y/tile*tw + rs[0].Min.X/tile
	}
	return len(rs) > 0, nil
}

// Marshal lays a frame out as: seq u32, w u16, h u16, n u16, then for each
// rectangle x, y, w, h u16, size u32 and the JPEG or PNG. All big endian. In place
// of one, which is never that short, four bytes say where the area was: x, y u16.
func (f Frame) Marshal() []byte {
	n := 10
	for _, r := range f.Rects {
		n += 12 + max(len(r.Data), moveSize)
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
		if r.Move {
			b = be.AppendUint32(b, moveSize)
			b = be.AppendUint16(b, uint16(r.From.X))
			b = be.AppendUint16(b, uint16(r.From.Y))
			continue
		}
		b = be.AppendUint32(b, uint32(len(r.Data)))
		b = append(b, r.Data...)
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
		if size == moveSize {
			r.Move, r.From = true, image.Pt(int(be.Uint16(b)), int(be.Uint16(b[2:])))
			if r.From.X+r.W > f.W || r.From.Y+r.H > f.H {
				return Frame{}, ErrFrame
			}
		} else {
			r.Data = b[:size]
		}
		b = b[size:]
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
		if r.Move {
			moveRect(dst, r)
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(r.Data))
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
