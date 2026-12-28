package screen

import (
	"image"
	"image/color"
	"math/rand"
	"testing"
)

const all = 1 << 30 // no limit on a frame's size

func grab(t testing.TB, f *Fake) *image.RGBA {
	img, err := f.Grab()
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func diff(a, b *image.RGBA) float64 {
	var s int
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		s += max(d, -d)
	}
	return float64(s) / float64(len(a.Pix))
}

func TestOnlyChangedTiles(t *testing.T) {
	f := NewFake(Monitor{W: 1000, H: 700})
	e := NewEncoder()
	fr, ok, _, err := e.Encode(grab(t, f), 70, all)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	area := 0
	for _, r := range fr.Rects {
		area += r.W * r.H
	}
	if area != 1000*700 {
		t.Fatalf("first frame covers %d pixels", area)
	}
	if _, ok, _, _ := e.Encode(grab(t, f), 70, all); ok {
		t.Fatal("unchanged picture produced a frame")
	}
	f.Fill(image.Rect(70, 70, 80, 80), color.RGBA{255, 255, 255, 255})
	fr, ok, _, _ = e.Encode(grab(t, f), 70, all)
	if !ok || len(fr.Rects) != 1 || fr.Rects[0].X != 64 || fr.Rects[0].Y != 64 || fr.Rects[0].W != 64 || fr.Rects[0].H != 64 {
		t.Fatalf("got %+v", fr.Rects)
	}
}

func TestRoundTripResizeAndRefine(t *testing.T) {
	f := NewFake(Monitor{W: 777, H: 333})
	e := NewEncoder()
	var dst *image.RGBA
	step := func(fr Frame) {
		t.Helper()
		p, err := ParseFrame(fr.Marshal())
		if err != nil {
			t.Fatal(err)
		}
		if dst == nil || dst.Rect.Dx() != p.W || dst.Rect.Dy() != p.H {
			dst = image.NewRGBA(image.Rect(0, 0, p.W, p.H))
		}
		if err := Apply(dst, p); err != nil {
			t.Fatal(err)
		}
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 30; i++ {
		if i == 10 {
			f.Resize(1281, 721)
		}
		_, m := f.Current()
		x, y := rng.Intn(m.W-60), rng.Intn(m.H-40)
		f.Fill(image.Rect(x, y, x+rng.Intn(60), y+rng.Intn(40)), color.RGBA{uint8(rng.Int()), 90, 90, 255})
		fr, ok, _, err := e.Encode(grab(t, f), 50, all)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			step(fr)
		}
	}
	rough := diff(grab(t, f), dst)
	fr, ok, _ := e.Refine(all)
	if !ok {
		t.Fatal("nothing to refine")
	}
	step(fr)
	fine := diff(grab(t, f), dst)
	if rough > 6 || fine > 2 || fine > rough {
		t.Fatalf("average error rough=%.2f fine=%.2f", rough, fine)
	}
	if _, ok, _ := e.Refine(all); ok {
		t.Fatal("refined twice")
	}
}

func TestMalformedFrame(t *testing.T) {
	fr, _, _, _ := NewEncoder().Encode(grab(t, NewFake(Monitor{W: 200, H: 200})), 50, all)
	b := fr.Marshal()
	for n := 0; n < len(b); n += 7 {
		if _, err := ParseFrame(b[:n]); err == nil {
			t.Fatalf("accepted a frame cut to %d bytes", n)
		}
	}
	if _, err := ParseFrame(append(b, 0)); err == nil {
		t.Fatal("accepted trailing bytes")
	}
}

func BenchmarkFullFrame1440x900(b *testing.B) {
	f := NewFake(Monitor{W: 1440, H: 900})
	rng := rand.New(rand.NewSource(1)) // text-like noise
	for i := 0; i < 20000; i++ {
		x, y := rng.Intn(1430), rng.Intn(890)
		f.Fill(image.Rect(x, y, x+rng.Intn(6), y+rng.Intn(3)), color.RGBA{20, 20, 20, 255})
	}
	img := grab(b, f)
	e := NewEncoder()
	n := 0
	for b.Loop() {
		e.Reset()
		fr, _, _, _ := e.Encode(img, 60, all)
		n = len(fr.Marshal())
	}
	b.ReportMetric(float64(n)/1024, "KB/frame")
}
