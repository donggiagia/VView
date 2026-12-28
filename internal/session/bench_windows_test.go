package session

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
)

// typeset draws lines of text as Windows does, ClearType and all.
func typeset(w, h int, lines []string) *image.RGBA {
	g, u := windows.NewLazySystemDLL("gdi32.dll"), windows.NewLazySystemDLL("user32.dll")
	call := func(d *windows.LazyDLL, name string, a ...uintptr) uintptr {
		r, _, _ := d.NewProc(name).Call(a...)
		return r
	}
	dc := call(g, "CreateCompatibleDC", 0)
	bi := struct {
		Size          uint32
		W, H          int32
		Planes, Bits  uint16
		C, S          uint32
		X, Y          int32
		Used, Matters uint32
	}{Size: 40, W: int32(w), H: -int32(h), Planes: 1, Bits: 32}
	var p unsafe.Pointer
	bmp := call(g, "CreateDIBSection", dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&p)), 0, 0)
	call(g, "SelectObject", dc, bmp)
	face, _ := windows.UTF16PtrFromString("Segoe UI")
	font := call(g, "CreateFontW", ^uintptr(15), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	call(g, "SelectObject", dc, font)
	r := [4]int32{0, 0, int32(w), int32(h)}
	call(u, "FillRect", dc, uintptr(unsafe.Pointer(&r)), call(g, "GetStockObject", 0))
	for i, s := range lines {
		t := windows.StringToUTF16(s)
		call(g, "TextOutW", dc, 10, uintptr(i*20+2), uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)-1))
	}
	call(g, "GdiFlush")
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range unsafe.Slice((*uint32)(p), w*h) {
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = uint8(v>>16), uint8(v>>8), uint8(v), 255
	}
	call(g, "DeleteDC", dc)
	call(g, "DeleteObject", bmp)
	call(g, "DeleteObject", font)
	return img
}

// office is a desktop with a photograph for wallpaper and a window of text.
type office struct {
	mu      sync.Mutex
	img     *image.RGBA
	paper   *image.RGBA // the document in the window
	page    image.Rectangle
	typed   int
	n       int         // changes so far
	changed []time.Time // when each was made
}

const offW, offH = 1920, 1080

func newOffice(photo bool) *office {
	words := []string{"báo", "cáo", "doanh", "thu", "tháng", "khách", "hàng", "đơn", "giá", "1.250.000", "ngày", "28/12", "kho", "thanh", "toán", "chuyển", "khoản", "VView", "điều", "khiển"}
	rnd := rand.New(rand.NewSource(7))
	var lines []string
	for i := 0; i < 400; i++ {
		s := ""
		for n := 4 + rnd.Intn(22); n > 0; n-- {
			s += words[rnd.Intn(len(words))] + " "
		}
		lines = append(lines, s)
	}
	o := &office{img: image.NewRGBA(image.Rect(0, 0, offW, offH)), page: image.Rect(300, 100, 1700, 900)}
	o.paper = typeset(1400, 8000, lines)
	for y := 0; y < offH; y++ {
		for x := 0; x < offW; x++ {
			c := color.RGBA{20, 60, 110, 255}
			if photo {
				f := func(a, b float64) uint8 {
					return uint8(110 + 70*math.Sin(float64(x)/a+float64(y)/b) + 25*math.Sin(float64(x*y)/9000) + float64(rnd.Intn(22)))
				}
				c = color.RGBA{f(190, 130), f(90, 210), f(300, 60), 255}
			}
			o.img.SetRGBA(x, y, c)
		}
	}
	o.scroll(0)
	o.mark()
	return o
}

func (o *office) scroll(y int) {
	draw.Draw(o.img, o.page, o.paper, image.Pt(0, y), draw.Src)
}

// mark numbers the picture so that the other side can tell how old it is.
func (o *office) mark() {
	for b := 0; b < 16; b++ {
		c := color.RGBA{0, 0, 0, 255}
		if o.n>>b&1 == 1 {
			c = color.RGBA{255, 255, 255, 255}
		}
		for _, p := range markAt {
			draw.Draw(o.img, image.Rect(b*8, 0, b*8+8, 16).Add(p), image.NewUniform(c), image.Point{}, draw.Src)
		}
	}
	o.changed = append(o.changed, time.Now())
}

// The picture is as old as the oldest of its marks.
var markAt = []image.Point{{}, {X: 960, Y: 512}, {X: 1700, Y: 1060}}

func readMark(img *image.RGBA) int {
	oldest := 1 << 16
	for _, p := range markAt {
		n := 0
		for b := 0; b < 16; b++ {
			if img.RGBAAt(p.X+b*8+4, p.Y+8).G > 127 {
				n |= 1 << b
			}
		}
		oldest = min(oldest, n)
	}
	return oldest
}

func (o *office) change(f func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	f()
	o.n++
	o.mark()
}

func (o *office) Monitors() []screen.Monitor {
	return []screen.Monitor{{W: offW, H: offH, Primary: true}}
}
func (o *office) Select(int) {}
func (o *office) Current() (int, screen.Monitor) {
	return 0, screen.Monitor{W: offW, H: offH, Primary: true}
}
func (o *office) Cursor() string { return "default" }
func (o *office) Close()         {}
func (o *office) Grab() (*image.RGBA, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	c := *o.img
	c.Pix = append([]byte(nil), o.img.Pix...)
	return &c, nil
}

// watcher is a viewer that notes how old each picture is.
type watcher struct {
	*Viewer
	o      *office
	mu     sync.Mutex
	img    *image.RGBA
	last   int
	delays []time.Duration
	shown  int
	first  time.Time // when something was to be seen
	whole  time.Time // when all of it was
	bytes  int
}

// covered says whether something has been painted everywhere.
func covered(img *image.RGBA) bool {
	for y := 8; y < img.Rect.Dy(); y += 16 {
		for x := 8; x < img.Rect.Dx(); x += 16 {
			if img.RGBAAt(x, y).A == 0 {
				return false
			}
		}
	}
	return true
}

func (w *watcher) frame(b []byte) {
	f, err := screen.ParseFrame(b)
	if err != nil {
		panic(err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.img == nil {
		w.img = image.NewRGBA(image.Rect(0, 0, f.W, f.H))
	}
	if err := screen.Apply(w.img, f); err != nil {
		panic(err)
	}
	w.bytes += len(b)
	now := time.Now()
	n := readMark(w.img)
	w.o.mu.Lock()
	defer w.o.mu.Unlock()
	if w.first.IsZero() {
		w.first = now
	}
	if w.whole.IsZero() && covered(w.img) {
		w.whole = now
	}
	if n > w.last && n < len(w.o.changed) {
		for i := w.last + 1; i <= n; i++ {
			w.delays = append(w.delays, now.Sub(w.o.changed[i]))
		}
		w.last = n
		w.shown++
	}
}

func (w *watcher) reset() { w.mu.Lock(); w.delays, w.shown, w.bytes = nil, 0, 0; w.mu.Unlock() }

func (w *watcher) settled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.o.mu.Lock()
	defer w.o.mu.Unlock()
	return w.last == w.o.n
}

func watch(t testing.TB, o *office) *watcher {
	r := newRig(t.(*testing.T))
	r.host.opt.NewScreen = func() (screen.Source, error) { return o, nil }
	r.host.opt.Clip = nil
	c, err := relay.Dial(context.Background(), r.url, key(), proto.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	w := &watcher{o: o}
	ready := make(chan struct{})
	w.Viewer, err = Connect(context.Background(), c, r.id, pass, ViewerOptions{OnCtl: func(Ctl) {}, OnFrame: func(b []byte) {
		<-ready
		w.frame(b)
		f, _ := screen.ParseFrame(b)
		w.Send(Ctl{T: CAck, N: f.Seq})
	}})
	if err != nil {
		t.Fatal(err)
	}
	close(ready)
	t.Cleanup(w.Close)
	return w
}

func (w *watcher) report(what string, took time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	d := slices.Clone(w.delays)
	slices.Sort(d)
	if len(d) == 0 {
		fmt.Printf("  %-28s nothing arrived\n", what)
		return
	}
	at := func(q float64) time.Duration { return d[int(q*float64(len(d)-1))].Round(time.Millisecond) }
	fmt.Printf("  %-28s delay %6v typical %6v worst 5%%, %4.1f pictures/s, %5d KB\n", what, at(.5), at(.95), float64(w.shown)/took.Seconds(), w.bytes>>10)
}

func until(limit time.Duration, f func() bool) time.Duration {
	begin := time.Now()
	for !f() && time.Since(begin) < limit {
		time.Sleep(5 * time.Millisecond)
	}
	return time.Since(begin)
}

// TestSpeed measures what a person would notice. VVIEW_BENCH=1 runs it.
func TestSpeed(t *testing.T) {
	if os.Getenv("VVIEW_BENCH") == "" {
		t.Skip("only a measurement")
	}
	for _, s := range []shape{good, home, poor} {
		if only := os.Getenv("VVIEW_LINE"); only != "" && !strings.HasPrefix(s.name, only+" ") {
			continue
		}
		for _, photo := range []bool{true, false} {
			t.Run(s.name, func(t *testing.T) {
				lines := onLine(t, s)
				o := newOffice(photo)
				began := time.Now()
				w := watch(t, o)
				open := time.Since(began)
				until(20*time.Second, func() bool { w.mu.Lock(); defer w.mu.Unlock(); return !w.whole.IsZero() })
				w.mu.Lock()
				fmt.Printf("%s, photo %v: connected %v, something to see %v later, all of it %v later, %d KB\n", s.name, photo, open.Round(time.Millisecond),
					w.first.Sub(began.Add(open)).Round(time.Millisecond), w.whole.Sub(began.Add(open)).Round(time.Millisecond), w.bytes>>10)
				w.mu.Unlock()
				if photo {
					return
				}
				w.reset() // typing starts at once, while the picture still sharpens
				rnd := rand.New(rand.NewSource(3))
				for i := 0; i < 30; i++ {
					o.change(func() {
						x := 320 + i*11
						draw.Draw(o.img, image.Rect(x, 300, x+10, 318), o.paper, image.Pt(10+rnd.Intn(300), 20*rnd.Intn(300)), draw.Src)
					})
					time.Sleep(100 * time.Millisecond)
				}
				until(10*time.Second, w.settled)
				w.report("typing", 3*time.Second)
				w.reset()
				for i := 0; i < 80; i++ {
					o.change(func() { o.scroll(i * 57) })
					time.Sleep(50 * time.Millisecond)
				}
				tail := until(20*time.Second, w.settled)
				w.report("scrolling a page", 4*time.Second+tail)
				var drops int64
				for _, l := range lines() {
					drops += l.drops.Load()
				}
				fmt.Printf("  %-28s %d packets\n", "lost or dropped", drops)
			})
		}
	}
}

// TestOutage cuts the line for a while. VVIEW_BENCH=1 runs it.
func TestOutage(t *testing.T) {
	if os.Getenv("VVIEW_BENCH") == "" {
		t.Skip("only a measurement")
	}
	for _, out := range []time.Duration{4 * time.Second, 10 * time.Second, 20 * time.Second} {
		t.Run(out.String(), func(t *testing.T) {
			lines := onLine(t, home)
			o := newOffice(false)
			w := watch(t, o)
			time.Sleep(2 * time.Second)
			for _, l := range lines() {
				l.cut.Store(true)
			}
			o.change(func() { o.scroll(400) })
			time.Sleep(out)
			for _, l := range lines() {
				l.cut.Store(false)
			}
			alive := func() bool {
				select {
				case <-w.Done():
					return false
				default:
					return true
				}
			}
			d := until(30*time.Second, func() bool { return !alive() || w.settled() })
			fmt.Printf("cut for %v: session alive %v, picture right again after %v\n", out, alive(), d.Round(time.Millisecond))
		})
	}
}
