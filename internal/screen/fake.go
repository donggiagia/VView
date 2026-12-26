package screen

import (
	"image"
	"image/color"
	"sync"
)

// Fake is a synthetic screen for tests and demos. It never touches the real
// desktop.
type Fake struct {
	mu   sync.Mutex
	mons []Monitor
	cur  int
	img  *image.RGBA
	Err  error // returned by Grab when set through SetErr
}

// NewFake makes a screen showing a colour gradient on each monitor.
func NewFake(mons ...Monitor) *Fake {
	f := &Fake{mons: withAll(mons)}
	f.paint()
	return f
}

func (f *Fake) paint() {
	m := f.mons[f.cur]
	f.img = image.NewRGBA(image.Rect(0, 0, m.W, m.H))
	for y := 0; y < m.H; y++ {
		for x := 0; x < m.W; x++ {
			f.img.SetRGBA(x, y, color.RGBA{uint8(x * 255 / m.W), uint8(y * 255 / m.H), uint8(60 + 90*f.cur), 255})
		}
	}
}

// Fill paints a solid rectangle.
func (f *Fake) Fill(r image.Rectangle, c color.RGBA) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			f.img.SetRGBA(x, y, c)
		}
	}
}

// Resize changes the first monitor's resolution and drops the others.
func (f *Fake) Resize(w, h int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mons, f.cur = []Monitor{{W: w, H: h, Primary: true}}, 0
	f.paint()
}

// SetErr makes Grab fail.
func (f *Fake) SetErr(err error) { f.mu.Lock(); f.Err = err; f.mu.Unlock() }

func (f *Fake) Monitors() []Monitor {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Monitor(nil), f.mons...)
}

func (f *Fake) Select(i int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 || i >= len(f.mons) {
		i = 0
	}
	f.cur = i
	f.paint()
}

func (f *Fake) Current() (int, Monitor) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur, f.mons[f.cur]
}

func (f *Fake) Grab() (*image.RGBA, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	c := *f.img
	c.Pix = append([]byte(nil), f.img.Pix...)
	return &c, nil
}

func (f *Fake) Cursor() string { return "default" }
func (f *Fake) Close()         {}
