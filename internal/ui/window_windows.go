package ui

import (
	"errors"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"vview/internal/i18n"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pPostMessage      = user32.NewProc("PostMessageW")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pSystemParameters = user32.NewProc("SystemParametersInfoW")
)

const (
	wmClose    = 0x10
	exStyle    = ^uintptr(19) // GWL_EXSTYLE
	toolWindow = 0x80         // WS_EX_TOOLWINDOW: no button in the taskbar
)

type rect struct{ L, T, R, B int32 }

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pShowWindow          = user32.NewProc("ShowWindow")
	pIsIconic            = user32.NewProc("IsIconic")
	pSetDpiCtx           = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	pGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pGetWindowLong       = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLong       = user32.NewProc("SetWindowLongPtrW")
	pGetPlacement        = user32.NewProc("GetWindowPlacement")
	pSetPlacement        = user32.NewProc("SetWindowPlacement")
	pMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pSetHook             = user32.NewProc("SetWindowsHookExW")
	pUnhook              = user32.NewProc("UnhookWindowsHookEx")
	pCallNextHook        = user32.NewProc("CallNextHookEx")

	comctl32         = windows.NewLazySystemDLL("comctl32.dll")
	pSetSubclass     = comctl32.NewProc("SetWindowSubclass")
	pDefSubclassProc = comctl32.NewProc("DefSubclassProc")
)

// ErrNoWebView means Microsoft's WebView2 component is missing.
var ErrNoWebView = errors.New("Máy này thiếu Microsoft Edge WebView2 Runtime. Cài từ trang của Microsoft rồi mở lại VView")

// PrepareProcess limits where libraries load from and makes coordinates real
// pixels on every monitor. Call it
// first, in every process that captures or draws.
func PrepareProcess() {
	// Libraries come from Windows' own folder only. The WebView2 package asks
	// for its loader by name first, which would run a file of that name lying
	// next to vview.exe, in Downloads for instance.
	if p := kernel32.NewProc("SetDefaultDllDirectories"); p.Find() == nil {
		p.Call(0x800) // LOAD_LIBRARY_SEARCH_SYSTEM32
	}
	if pSetDpiCtx.Find() == nil {
		pSetDpiCtx.Call(^uintptr(3)) // per-monitor aware, version 2 (-4)
	}
}

func dpi() int {
	if pGetDpiForSystem.Find() != nil {
		return 96
	}
	d, _, _ := pGetDpiForSystem.Call()
	return max(int(d), 96)
}

// Ways for a window to fill the screen.
const (
	ModeNormal = "normal"
	ModeMax    = "max"
	ModeFull   = "full" // covers the whole monitor, taskbar included
	ModeMin    = "min"  // in the taskbar only, to come back as it was
)

type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}

// SetMode changes how the window fills the monitor it is on, from any
// goroutine.
func (w *Window) SetMode(mode string) {
	w.v.Dispatch(func() {
		h := uintptr(w.v.Window())
		const style, framed = ^uintptr(15), 0x00CF0000 // GWL_STYLE, WS_OVERLAPPEDWINDOW
		cur, _, _ := pGetWindowLong.Call(h, style)
		if mode == ModeMin {
			pShowWindow.Call(h, 6) // SW_MINIMIZE
			return
		}
		if mode == ModeFull {
			if cur&framed == 0 {
				return
			}
			w.place = [11]uint32{44} // WINDOWPLACEMENT with its size filled in
			pGetPlacement.Call(h, uintptr(unsafe.Pointer(&w.place)))
			mon, _, _ := pMonitorFromWindow.Call(h, 2) // nearest
			mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
			pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
			pSetWindowLong.Call(h, style, cur&^framed)
			r := mi.monitor
			pSetWindowPos.Call(h, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x220) // NOOWNERZORDER|FRAMECHANGED
			return
		}
		if cur&framed == 0 {
			pSetWindowLong.Call(h, style, cur|framed)
			pSetPlacement.Call(h, uintptr(unsafe.Pointer(&w.place)))
			pSetWindowPos.Call(h, 0, 0, 0, 0, 0, 0x227) // the same, NOSIZE|NOMOVE|NOZORDER
		}
		pShowWindow.Call(h, map[bool]uintptr{true: 3, false: 9}[mode == ModeMax]) // SW_MAXIMIZE, SW_RESTORE
	})
}

// Window is one WebView2 window. It must be created and run on the main
// thread.
type Window struct {
	v     webview2.WebView
	place [11]uint32 // where it was before it covered the screen

	corner bool
	tucked bool // put away at the right edge
	open   rect // where it was before that
	least  [2]int
}

// WindowOptions describes a window. Sizes are in CSS pixels.
type WindowOptions struct {
	Title, URL, DataDir string
	W, H                int
	Fixed               bool // cannot be resized
	ToTray              bool // minimizing closes it; the tray icon remains
	Corner              bool // sits at the lower right, above other windows and not in the taskbar
	Quiet               bool // appears without taking the keyboard
}

// creating holds the options while the library makes a window, which leaves
// no say in where it appears or whether it takes the keyboard.
var creating struct {
	quiet bool
	x, y  int32
	move  bool
}

type createStruct struct {
	params, inst, menu, parent uintptr
	cy, cx, y, x               int32
}

var onCreate = windows.NewCallback(func(code, w, l uintptr) uintptr {
	switch code {
	case 3: // HCBT_CREATEWND
		cs := **(***createStruct)(unsafe.Pointer(&l))
		if creating.move && cs.parent == 0 && cs.cx > 200 {
			cs.x, cs.y = creating.x, creating.y
			// Before it is ever shown, or the taskbar would get a button.
			pSetWindowLong.Call(w, exStyle, toolWindow)
		}
	case 5: // HCBT_ACTIVATE
		if creating.quiet {
			return 1
		}
	}
	r, _, _ := pCallNextHook.Call(0, code, w, l)
	return r
})

var toTray = windows.NewCallback(func(h, m, w, l, _, _ uintptr) uintptr {
	if m == 0x112 && w&0xFFF0 == 0xF020 { // WM_SYSCOMMAND, SC_MINIMIZE
		pPostMessage.Call(h, wmClose, 0, 0)
		return 0
	}
	r, _, _ := pDefSubclassProc.Call(h, m, w, l)
	return r
})

var onClose func() bool

var askClose = windows.NewCallback(func(h, m, w, l, _, _ uintptr) uintptr {
	if m == 0x112 && w&0xFFF0 == 0xF060 && onClose() { // WM_SYSCOMMAND, SC_CLOSE: the X or Alt+F4
		return 0
	}
	r, _, _ := pDefSubclassProc.Call(h, m, w, l)
	return r
})

// OnClose has f called when the user closes the window. If f returns true the
// window stays. Call it once, before Run.
func (w *Window) OnClose(f func() bool) {
	onClose = f
	pSetSubclass.Call(uintptr(w.v.Window()), askClose, 2, 0)
}

// HasWebView reports whether windows can be shown at all.
func HasWebView() bool {
	ver, err := webviewloader.GetInstalledVersion()
	return err == nil && ver != ""
}

// NewWindow opens a page.
func NewWindow(o WindowOptions) (*Window, error) {
	if !HasWebView() {
		return nil, ErrNoWebView
	}
	d := dpi()
	metric := func(i uintptr) int { n, _, _ := pGetSystemMetrics.Call(i); return int(n) }
	pw, ph := min(o.W*d/96, metric(0)-40), min(o.H*d/96, metric(1)-80)
	if o.Corner {
		var work rect
		pSystemParameters.Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
		ph = min(ph, int(work.B-work.T)-80*d/96)
		creating.x, creating.y = work.R-int32(pw+12*d/96), work.B-int32(ph+12*d/96)
	}
	creating.move, creating.quiet = o.Corner, o.Quiet
	if o.Corner || o.Quiet {
		hook, _, _ := pSetHook.Call(5, onCreate, 0, uintptr(windows.GetCurrentThreadId())) // WH_CBT
		defer pUnhook.Call(hook)
	}
	v := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: o.DataDir, AutoFocus: true,
		WindowOptions: webview2.WindowOptions{Title: o.Title, Width: uint(pw), Height: uint(ph), IconId: 1, Center: !o.Corner}})
	if v == nil {
		return nil, ErrNoWebView
	}
	w := &Window{v: v, corner: o.Corner}
	if o.Fixed {
		v.SetSize(pw, ph, webview2.HintFixed)
	} else {
		w.least = [2]int{min(o.W, 480) * d / 96, 320 * d / 96}
		v.SetSize(w.least[0], w.least[1], webview2.HintMin)
	}
	if o.Corner {
		h := uintptr(v.Window())
		pSetWindowLong.Call(h, exStyle, toolWindow)
		w.frame(true)
		pSetWindowPos.Call(h, ^uintptr(0), 0, 0, 0, 0, 0x33) // topmost; NOSIZE|NOMOVE|NOACTIVATE|FRAMECHANGED
	}
	if o.ToTray {
		pSetSubclass.Call(uintptr(v.Window()), toTray, 1, 0)
	}
	if o.Quiet {
		w.Raise()
	}
	v.Navigate(o.URL)
	return w, nil
}

// Run shows the window until it is closed.
func (w *Window) Run() { w.v.Run() }

// Close closes the window from any goroutine.
func (w *Window) Close() { w.v.Destroy() }

// Show brings the window to the front, from any goroutine.
func (w *Window) Show() {
	h := uintptr(w.v.Window())
	w.Tuck(false)
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE
	}
	pSetForegroundWindow.Call(h)
}

// Raise puts the window above the others without taking the keyboard, which
// may be in use by someone typing from the other machine.
func (w *Window) Raise() {
	if w.corner {
		return // always above, unless put away on purpose
	}
	h := uintptr(w.v.Window())
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 4) // SW_SHOWNOACTIVATE
	}
	for _, after := range []uintptr{^uintptr(0), ^uintptr(1)} { // topmost, then ordinary again
		pSetWindowPos.Call(h, after, 0, 0, 0, 0, 0x13) // NOSIZE|NOMOVE|NOACTIVATE
	}
}

// Tuck puts a corner window away, leaving a tab at the right edge of the
// screen, or brings it back. The page follows by its width. Any goroutine.
func (w *Window) Tuck(away bool) {
	if !w.corner {
		return
	}
	w.v.Dispatch(func() {
		if away == w.tucked {
			return
		}
		w.tucked = away
		h, d := uintptr(w.v.Window()), int32(dpi())
		mon, _, _ := pMonitorFromWindow.Call(h, 2) // nearest
		mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
		pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		work, r := mi.work, w.open
		if away {
			pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&w.open)))
			w.v.SetSize(0, 0, webview2.HintMin)
			wd, ht := 28*d/96, 92*d/96
			y := (work.T + work.B - ht) / 2
			r = rect{work.R - wd, y, work.R, y + ht}
		} else {
			w.v.SetSize(w.least[0], w.least[1], webview2.HintMin)
			// The screen may have become smaller meanwhile.
			dx, dy := min(0, work.R-r.R), min(0, work.B-r.B)
			r = rect{r.L + dx, r.T + dy, r.R + dx, r.B + dy}
		}
		w.frame(!away)
		pSetWindowPos.Call(h, ^uintptr(0), uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x30) // topmost; NOACTIVATE|FRAMECHANGED
	})
}

// frame gives a corner window its title bar, without the buttons that need a
// taskbar, or takes it away.
func (w *Window) frame(on bool) {
	const style, framed, boxes = ^uintptr(15), 0x00CF0000, 0x00030000
	h := uintptr(w.v.Window())
	cur, _, _ := pGetWindowLong.Call(h, style)
	cur &^= framed
	if on {
		cur |= framed &^ boxes
	}
	pSetWindowLong.Call(h, style, cur)
}

// CloseTucked closes the window if only its tab is left.
func (w *Window) CloseTucked() {
	w.v.Dispatch(func() {
		if w.tucked {
			w.Close()
		}
	})
}

// Ask puts a question, already translated, and reports whether the answer was
// yes. yesFirst has Enter mean yes.
func Ask(text string, yesFirst bool) bool {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("VView")
	const yes = 6
	kind := uint32(windows.MB_YESNO | windows.MB_ICONQUESTION | windows.MB_SETFOREGROUND)
	if !yesFirst {
		kind |= windows.MB_DEFBUTTON2
	}
	r, _ := windows.MessageBox(0, t, c, kind)
	return r == yes
}

// Alert shows a plain message box.
func Alert(text string) {
	t, _ := windows.UTF16PtrFromString(i18n.T(text))
	c, _ := windows.UTF16PtrFromString("VView")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
}
