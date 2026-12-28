package screen

import (
	"image"
	"image/color"
	"image/draw"
	"math/rand"
	"testing"
)

// noise is a picture in which every row is unlike the others.
func noise(w, h int, seed int64) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	rng := rand.New(rand.NewSource(seed))
	for i := 0; i < len(m.Pix); i += 4 {
		v := uint8(255)
		if rng.Intn(4) == 0 {
			v = 30
		}
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = v, v, v, 255
	}
	return m
}

func clone(m *image.RGBA) *image.RGBA {
	c := *m
	c.Pix = append([]byte(nil), m.Pix...)
	return &c
}

// send passes a frame through the wire format and paints it.
func send(t *testing.T, dst *image.RGBA, f Frame) {
	t.Helper()
	p, err := ParseFrame(f.Marshal())
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(dst, p); err != nil {
		t.Fatal(err)
	}
}

func TestScrollingIsMoved(t *testing.T) {
	const w, h = 900, 700
	paper := noise(620, 4000, 1)
	page := image.Rect(130, 77, 750, 613) // not in line with the tiles
	img := noise(w, h, 2)
	at := 1500
	show := func() { draw.Draw(img, page, paper, image.Pt(0, at), draw.Src) }
	show()
	e := NewEncoder()
	e.Moves, e.PNG = true, true
	f, _, _, err := e.Encode(img, 90, all)
	if err != nil {
		t.Fatal(err)
	}
	full := len(f.Marshal())
	dst := image.NewRGBA(img.Rect)
	send(t, dst, f)
	for i, by := range []int{57, 57, -120, 3, -200, 300, -1, 64} {
		at += by
		show()
		// Something else changes at the same time.
		draw.Draw(img, image.Rect(735, 100+i*30, 748, 130+i*30), image.NewUniform(color.RGBA{0, 0, 200, 255}), image.Point{}, draw.Src)
		f, ok, more, err := e.Encode(clone(img), 90, all)
		if err != nil || !ok || more {
			t.Fatal(ok, more, err)
		}
		send(t, dst, f)
		// What came into view is a strip, and tiles are 64 high.
		if n := len(f.Marshal()); n > full*(abs(by)+3*tile)/h {
			t.Errorf("scrolled by %d: %d bytes, the whole picture being %d", by, n, full)
		}
		if d := diff(img, dst); d > 12 {
			t.Errorf("scrolled by %d: average error %.1f", by, d)
		}
	}
	for {
		f, ok, err := e.Refine(20 << 10)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		send(t, dst, f)
	}
	if e.Reset(); diff(img, dst) > 12 {
		t.Error("wrong after sharpening")
	}
}

func TestNoMovesForThoseWhoCannot(t *testing.T) {
	paper := noise(640, 2000, 1)
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	e := NewEncoder()
	for i := range 3 {
		draw.Draw(img, img.Rect, paper, image.Pt(0, i*50), draw.Src)
		f, _, _, _ := e.Encode(img, 60, all)
		for _, r := range f.Rects {
			if r.Move {
				t.Fatal("moved")
			}
		}
	}
}

// A slow line gets a picture in parts, each made from what is there by then.
func TestFramesKeepToTheBudget(t *testing.T) {
	a, b := noise(1000, 800, 1), noise(1000, 800, 2)
	e := NewEncoder()
	e.Moves = true
	dst := image.NewRGBA(a.Rect)
	img, n := a, 0
	for more := true; more; n++ {
		if n == 2 {
			img = b
		}
		if n > 100 {
			t.Fatal("never done")
		}
		var f Frame
		var err error
		if f, _, more, err = e.Encode(img, 60, 30<<10); err != nil {
			t.Fatal(err)
		}
		send(t, dst, f)
	}
	if n < 4 {
		t.Fatalf("all in %d frames", n)
	}
	if d := diff(b, dst); d > 40 {
		t.Fatalf("average error %.1f: parts of the old picture stayed", d)
	}
	if _, ok, _, _ := e.Encode(b, 60, 30<<10); ok {
		t.Fatal("there was more")
	}
}

func TestHostileMoves(t *testing.T) {
	good := Frame{Seq: 1, W: 100, H: 100, Rects: []Rect{{X: 10, Y: 10, W: 50, H: 50, Move: true, From: image.Pt(50, 50)}}}
	if _, err := ParseFrame(good.Marshal()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{X: 51, Y: 0}, {X: 0, Y: 51}, {X: 65535, Y: 65535}} {
		good.Rects[0].From = p
		if _, err := ParseFrame(good.Marshal()); err == nil {
			t.Errorf("accepted a move from %v", p)
		}
	}
}

func BenchmarkScroll1080p(b *testing.B) {
	paper := noise(1920, 4000, 1)
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	e := NewEncoder()
	e.Moves = true
	i := 0
	for b.Loop() {
		draw.Draw(img, img.Rect, paper, image.Pt(0, i%50*57), draw.Src)
		i++
		e.Encode(img, 60, all)
	}
}

func TestTextIsExactAndPhotosAreNot(t *testing.T) {
	img := noise(640, 256, 3) // two colours
	for y := 0; y < 128; y++ {
		for x := 320; x < 640; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y * 2), uint8(x * y / 99), 255})
		}
	}
	e := NewEncoder()
	e.PNG = true
	f, _, _, err := e.Encode(img, 50, all)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewRGBA(img.Rect)
	send(t, dst, f)
	for y := 0; y < 256; y++ {
		for x := 0; x < 640; x++ {
			if (x < 320 || y >= 128) && img.RGBAAt(x, y) != dst.RGBAAt(x, y) {
				t.Fatalf("text differs at %d,%d", x, y)
			}
		}
	}
	f, ok, _ := e.Refine(all)
	if !ok {
		t.Fatal("the photograph stays rough")
	}
	for _, r := range f.Rects {
		if r.X < 320 || r.Y >= 128 {
			t.Fatalf("sharpened text at %d,%d", r.X, r.Y)
		}
	}
	if _, ok, _ := e.Refine(all); ok {
		t.Fatal("sharpened twice")
	}
}

// Every tile has few colours, but all of them together do not.
func TestManyColoursInAll(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 700, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 700; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x/64*20 + x%9), uint8(y / 64 * 50), uint8(y % 11), 255})
		}
	}
	e := NewEncoder()
	e.PNG = true
	f, _, more, err := e.Encode(img, 50, all)
	if err != nil || more {
		t.Fatal(more, err)
	}
	dst := image.NewRGBA(img.Rect)
	send(t, dst, f)
	if d := diff(img, dst); d != 0 {
		t.Fatalf("average error %.2f in %d parts", d, len(f.Rects))
	}
}
