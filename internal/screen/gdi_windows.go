package screen

import (
	"fmt"
	"image"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"vview/internal/desktop"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	pGetDC               = user32.NewProc("GetDC")
	pReleaseDC           = user32.NewProc("ReleaseDC")
	pEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pGetCursorInfo       = user32.NewProc("GetCursorInfo")
	pLoadCursor          = user32.NewProc("LoadCursorW")
	pOpenInputDesktop    = user32.NewProc("OpenInputDesktop")
	pCloseDesktop        = user32.NewProc("CloseDesktop")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")
)

const (
	srcCopy    = 0x00CC0020
	captureBlt = 0x40000000
)

type rect struct{ L, T, R, B int32 }

type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

type bitmapInfo struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Compression   uint32
	SizeImage     uint32
	XPPM, YPPM    int32
	Used, Imp     uint32
	Colors        [1]uint32
}

type cursorInfo struct {
	Size, Flags uint32
	Cursor      windows.Handle
	X, Y        int32
}

type gdi struct {
	mons    []Monitor
	cur     int
	checked time.Time

	mem, bmp, old uintptr
	bits          []uint32
	out           *image.RGBA
	cursors       map[windows.Handle]string
	follow        *desktop.Follower // nil: stay on our own desktop
}

// NewGDI captures the real desktop.
func NewGDI() (Source, error) { return newGDI(nil) }

// NewFollowing is NewGDI for a service: it also shows sign-in, the lock screen
// and UAC. The calling goroutine keeps its thread until it ends, and the
// thread ends with it.
func NewFollowing() (Source, error) {
	runtime.LockOSThread()
	f := &desktop.Follower{}
	f.Sync() // if this fails now, Grab tries again
	return newGDI(f)
}

func newGDI(f *desktop.Follower) (Source, error) {
	g := &gdi{cursors: map[windows.Handle]string{}, follow: f}
	for id, css := range map[uintptr]string{
		32512: "default", 32513: "text", 32514: "wait", 32515: "crosshair",
		32642: "nwse-resize", 32643: "nesw-resize", 32644: "ew-resize", 32645: "ns-resize",
		32646: "move", 32648: "not-allowed", 32649: "pointer", 32650: "progress", 32651: "help",
	} {
		if h, _, _ := pLoadCursor.Call(0, id); h != 0 {
			g.cursors[windows.Handle(h)] = css
		}
	}
	g.refresh()
	if len(g.mons) == 0 {
		return nil, fmt.Errorf("no monitor found")
	}
	g.Select(-1)
	return g, nil
}

var enumTarget *[]Monitor // only touched while enumLock is held
var enumLock = make(chan struct{}, 1)

var enumCB = windows.NewCallback(func(hm, _, _, _ uintptr) uintptr {
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if r, _, _ := pGetMonitorInfo.Call(hm, uintptr(unsafe.Pointer(&mi))); r != 0 {
		*enumTarget = append(*enumTarget, Monitor{int(mi.Monitor.L), int(mi.Monitor.T),
			int(mi.Monitor.R - mi.Monitor.L), int(mi.Monitor.B - mi.Monitor.T), mi.Flags&1 != 0, false})
	}
	return 1
})

func listMonitors() []Monitor {
	enumLock <- struct{}{}
	defer func() { <-enumLock }()
	var ms []Monitor
	enumTarget = &ms
	pEnumDisplayMonitors.Call(0, 0, enumCB, 0)
	enumTarget = nil
	return withAll(ms)
}

func (g *gdi) refresh() {
	g.checked = time.Now()
	ms := listMonitors()
	if len(ms) == 0 {
		return // transient while displays are being reconfigured
	}
	was := Monitor{}
	if g.cur < len(g.mons) {
		was = g.mons[g.cur]
	}
	g.mons = ms
	if g.cur >= len(ms) {
		g.Select(-1)
	} else if ms[g.cur] != was {
		g.free()
	}
}

func (g *gdi) Monitors() []Monitor { return append([]Monitor(nil), g.mons...) }

func (g *gdi) Select(i int) {
	if i < 0 || i >= len(g.mons) {
		i = 0
		for j, m := range g.mons {
			if m.Primary {
				i = j
			}
		}
	}
	g.cur = i
	g.free()
}

func (g *gdi) Current() (int, Monitor) { return g.cur, g.mons[g.cur] }

func (g *gdi) free() {
	if g.mem != 0 {
		pSelectObject.Call(g.mem, g.old)
		pDeleteObject.Call(g.bmp)
		pDeleteDC.Call(g.mem)
	}
	g.mem, g.bmp, g.old, g.bits, g.out = 0, 0, 0, nil, nil
}

func (g *gdi) Close() { g.free() }

func (g *gdi) alloc(dc uintptr) error {
	m := g.mons[g.cur]
	if m.W <= 0 || m.H <= 0 || m.W > maxDim || m.H > maxDim {
		return fmt.Errorf("odd monitor size %dx%d", m.W, m.H)
	}
	g.mem, _, _ = pCreateCompatibleDC.Call(dc)
	if g.mem == 0 {
		return fmt.Errorf("CreateCompatibleDC failed")
	}
	bi := bitmapInfo{Size: 40, Width: int32(m.W), Height: -int32(m.H), Planes: 1, Bits: 32}
	var p unsafe.Pointer
	g.bmp, _, _ = pCreateDIBSection.Call(g.mem, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&p)), 0, 0)
	if g.bmp == 0 {
		pDeleteDC.Call(g.mem)
		g.mem = 0
		return fmt.Errorf("CreateDIBSection failed")
	}
	g.old, _, _ = pSelectObject.Call(g.mem, g.bmp)
	g.bits = unsafe.Slice((*uint32)(p), m.W*m.H)
	g.out = image.NewRGBA(image.Rect(0, 0, m.W, m.H))
	return nil
}

func desktopReadable() bool {
	const desktopReadObjects = 1
	h, _, _ := pOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if h == 0 {
		return false
	}
	pCloseDesktop.Call(h)
	return true
}

func (g *gdi) Grab() (*image.RGBA, error) {
	if g.follow != nil {
		moved, err := g.follow.Sync()
		if err != nil {
			return nil, ErrBlocked
		}
		if moved { // handles belong to the desktop they were made on
			g.free()
			g.checked = time.Time{}
		}
	}
	if time.Since(g.checked) > time.Second {
		g.refresh()
	}
	if g.follow == nil && !desktopReadable() {
		return nil, ErrBlocked
	}
	dc, _, _ := pGetDC.Call(0)
	if dc == 0 {
		return nil, ErrBlocked
	}
	defer pReleaseDC.Call(0, dc)
	if g.mem == 0 {
		if err := g.alloc(dc); err != nil {
			return nil, err
		}
	}
	m := g.mons[g.cur]
	r, _, _ := pBitBlt.Call(g.mem, 0, 0, uintptr(m.W), uintptr(m.H), dc, uintptr(m.X), uintptr(m.Y), srcCopy|captureBlt)
	if r == 0 {
		return nil, ErrBlocked
	}
	dst := unsafe.Slice((*uint32)(unsafe.Pointer(&g.out.Pix[0])), len(g.bits))
	for i, v := range g.bits { // BGRX → RGBA
		dst[i] = v&0x0000ff00 | v>>16&0xff | v&0xff<<16 | 0xff000000
	}
	return g.out, nil
}

func (g *gdi) Cursor() string {
	ci := cursorInfo{Size: uint32(unsafe.Sizeof(cursorInfo{}))}
	if r, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 || ci.Flags&1 == 0 {
		return "default"
	}
	if c, ok := g.cursors[ci.Cursor]; ok {
		return c
	}
	return "default"
}
