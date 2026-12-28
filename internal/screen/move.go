package screen

import (
	"bytes"
	"encoding/binary"
	"image"
	"math/bits"
	"slices"
	"sync"
)

// Scrolling changes most of a window, yet nearly all of it was on the screen a
// moment ago. Telling the other side where to find it costs a few bytes in
// place of a picture.

const (
	minMoved = 6  // changed tiles worth a search
	minVotes = 24 // rows that must agree on how far things moved
	minRun   = 12 // rows worth a move of their own
)

// move finds what was scrolled up or down, moves it in the picture the other
// side has and returns the steps. They are in an order in which none reads
// what another has written.
func (e *Encoder) move(img *image.RGBA, tw int) []Rect {
	box := e.changed(img, tw)
	if box.Dy() < 2*minRun || box.Dx() < tile/2 {
		return nil
	}
	var cols []image.Rectangle // strips as wide as a tile, but not beyond the box
	for x := box.Min.X; x < box.Max.X; {
		next := min((x/tile+1)*tile, box.Max.X)
		cols = append(cols, image.Rect(x, box.Min.Y, next, box.Max.Y))
		x = next
	}
	votes := make([]map[int]int, len(cols))
	var wg sync.WaitGroup
	for i, c := range cols {
		wg.Go(func() { votes[i] = shifts(img, e.prev, c) })
	}
	wg.Wait()
	all := map[int]int{}
	for _, v := range votes {
		for d, n := range v {
			all[d] += n
		}
	}
	by, most := 0, minVotes-1
	for d, n := range all {
		if n > most || n == most && by != 0 && abs(d) < abs(by) {
			by, most = d, n
		}
	}
	if by == 0 {
		return nil
	}

	var out []Rect
	open := map[[2]int]int{} // rows → index in out of a move that ends at this strip
	for _, c := range cols {
		next := map[[2]int]int{}
		for _, r := range runs(img, e.prev, c, by) {
			if i, ok := open[r]; ok {
				out[i].W += c.Dx()
				next[r] = i
				continue
			}
			out = append(out, Rect{X: c.Min.X, Y: r[0], W: c.Dx(), H: r[1] - r[0], Move: true, From: image.Pt(c.Min.X, r[0]-by)})
			next[r] = len(out) - 1
		}
		open = next
	}
	rough := slices.Contains(e.rough, true)
	for _, r := range out {
		moveRect(e.prev, r)
		if rough {
			for ty := r.Y / tile; ty*tile < r.Y+r.H; ty++ {
				for tx := r.X / tile; tx*tile < r.X+r.W; tx++ {
					e.rough[ty*tw+tx] = true
				}
			}
		}
	}
	return out
}

func abs(n int) int { return max(n, -n) }

// changed is the smallest box around every pixel that differs.
func (e *Encoder) changed(img *image.RGBA, tw int) image.Rectangle {
	var box image.Rectangle
	for i, d := range e.dirty {
		if !d {
			continue
		}
		t := tileBounds(e.prev.Rect, i%tw, i/tw)
		if t.In(box) {
			continue
		}
		for y := t.Min.Y; y < t.Max.Y; y++ {
			a, b := row(img, t.Min.X, t.Max.X, y), row(e.prev, t.Min.X, t.Max.X, y)
			if bytes.Equal(a, b) {
				continue
			}
			x0, x1 := 0, len(a)
			for a[x0] == b[x0] {
				x0++
			}
			for a[x1-1] == b[x1-1] {
				x1--
			}
			box = box.Union(image.Rect(t.Min.X+x0/4, y, t.Min.X+(x1+3)/4, y+1))
		}
	}
	return box
}

// row is part of a line, in coordinates that start at the picture's corner.
func row(m *image.RGBA, x0, x1, y int) []byte {
	o := y*m.Stride + x0*4
	return m.Pix[o : o+(x1-x0)*4]
}

// shifts counts, for the rows of a strip that are found once elsewhere in the
// old picture, how far they came.
func shifts(img, old *image.RGBA, c image.Rectangle) map[int]int {
	was := make(map[uint64]int, c.Dy())
	for y := c.Min.Y; y < c.Max.Y; y++ {
		k := hash(row(old, c.Min.X, c.Max.X, y))
		if _, twice := was[k]; twice {
			was[k] = -1
		} else {
			was[k] = y
		}
	}
	votes := map[int]int{}
	for y := c.Min.Y; y < c.Max.Y; y++ {
		if o, ok := was[hash(row(img, c.Min.X, c.Max.X, y))]; ok && o >= 0 && o != y {
			votes[y-o]++
		}
	}
	return votes
}

func hash(b []byte) uint64 {
	h := uint64(len(b))
	for ; len(b) >= 8; b = b[8:] {
		hi, lo := bits.Mul64(h^binary.LittleEndian.Uint64(b), 0x9e3779b97f4a7c15)
		h = hi ^ lo ^ 0xa0761d6478bd642f
	}
	if len(b) >= 4 {
		h = (h ^ uint64(binary.LittleEndian.Uint32(b))) * 0xe7037ed1a0b428db
	}
	return h
}

// runs finds the rows of a strip that are the old ones moved by so much, as
// [from, to), in the order in which they can be moved.
func runs(img, old *image.RGBA, c image.Rectangle, by int) (out [][2]int) {
	from, news := -1, false
	end := func(y int) {
		if from >= 0 && news && y-from >= minRun {
			out = append(out, [2]int{from, y})
		}
		from, news = -1, false
	}
	for y := c.Min.Y; y < c.Max.Y; y++ {
		now := row(img, c.Min.X, c.Max.X, y)
		if y-by < 0 || y-by >= old.Rect.Dy() || !bytes.Equal(now, row(old, c.Min.X, c.Max.X, y-by)) {
			end(y)
			continue
		}
		if from < 0 {
			from = y
		}
		news = news || !bytes.Equal(now, row(old, c.Min.X, c.Max.X, y))
	}
	end(c.Max.Y)
	if by > 0 { // moving down: the lowest first
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

// moveRect copies part of a picture within it.
func moveRect(m *image.RGBA, r Rect) {
	for i := 0; i < r.H; i++ {
		y := i
		if r.From.Y < r.Y {
			y = r.H - 1 - i
		}
		copy(row(m, r.X, r.X+r.W, r.Y+y), row(m, r.From.X, r.From.X+r.W, r.From.Y+y))
	}
}
