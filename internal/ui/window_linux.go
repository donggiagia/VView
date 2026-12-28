package ui

import (
	"errors"
	"log"
	"os"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ErrNoWebView means WebKitGTK is missing.
var ErrNoWebView = errors.New("Máy này thiếu WebKitGTK. Cài gói libwebkit2gtk-4.1-0 rồi mở lại VView")

// PrepareProcess sets what the libraries read from the environment. Call it
// first, in every process.
func PrepareProcess() {
	// The fast path between WebKit and the graphics driver shows nothing at
	// all with some drivers, NVIDIA's and those of virtual machines above all.
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
}

// Window is one WebKitGTK window. It must be created and run on the main
// thread.
type Window struct {
	win, view uintptr
	toTray    bool
	corner    bool
	tucked    bool // put away at the right edge
	open      area // where it was before that
	least     [2]int32
	full      bool
	onClose   func() bool
}

var theWindow *Window // there is one per process

const (
	stateIconified = 1 << 1
	hintUtility    = 5
	southEast      = 9
)

func connect(o uintptr, signal string, f any) {
	gtk.signalConnect(o, signal, purego.NewCallback(f), 0, 0, 0)
}

// workarea is the monitor a window is on, or the main one, without panels.
func workarea(win uintptr) (r area) {
	d := gtk.displayGetDefault()
	var m uintptr
	if win != 0 {
		if g := gtk.widgetGetWindow(win); g != 0 {
			m = gtk.displayMonitorAt(d, g)
		}
	}
	if m == 0 {
		m = gtk.displayGetPrimary(d)
	}
	if m == 0 {
		m = gtk.displayGetMonitor(d, 0)
	}
	if m == 0 {
		return area{W: 1024, H: 768}
	}
	gtk.monitorGetWorkarea(m, &r)
	return r
}

// NewWindow opens a page.
func NewWindow(o WindowOptions) (*Window, error) {
	if err := openGTK(); err != nil {
		return nil, err
	}
	if err := openWebKit(); err != nil {
		log.Print(err)
		return nil, ErrNoWebView
	}
	work := workarea(0)
	pw, ph := min(int32(o.W), work.W-20), min(int32(o.H), work.H-40)
	w := &Window{win: gtk.windowNew(0), corner: o.Corner, toTray: o.ToTray}
	theWindow = w
	gtk.windowSetTitle(w.win, o.Title)

	ctx := gtk.webContextNew() // keeps nothing on disk
	const noProxy = 1
	gtk.webDataSetProxy(gtk.webContextGetData(ctx), noProxy, 0) // our pages come from this very machine
	const allow = 0 // or sound waits for a click in the page
	w.view = gtk.newWebView(gtk.webViewType(), "is-ephemeral", 1, "web-context", ctx, "website-policies", gtk.webPolicies("autoplay", allow, 0), 0)
	s := gtk.webViewGetSettings(w.view)
	gtk.webSettingsGesture(s, 0)
	if os.Getenv("VVIEW_CONSOLE") != "" {
		gtk.webSettingsConsole(s, 1)
	}
	gtk.containerAdd(w.win, w.view)

	if o.Fixed {
		gtk.widgetSetSizeRequest(w.view, pw, ph)
		gtk.windowSetResizable(w.win, 0)
	} else {
		w.least = [2]int32{min(int32(o.W), 480), 320}
		gtk.widgetSetSizeRequest(w.view, w.least[0], w.least[1])
		gtk.windowSetDefaultSize(w.win, pw, ph)
	}
	if o.Corner {
		gtk.windowSetTypeHint(w.win, hintUtility)
		gtk.windowSetSkipTaskbar(w.win, 1)
		gtk.windowSetSkipPager(w.win, 1)
		gtk.windowSetKeepAbove(w.win, 1)
		gtk.windowSetGravity(w.win, southEast) // places count to the outside of the frame
		gtk.windowMove(w.win, work.X+work.W-pw-12, work.Y+work.H-ph-12)
	} else {
		gtk.windowSetPosition(w.win, 1) // centre
	}
	if o.Quiet {
		gtk.windowSetFocusOnMap(w.win, 0)
	}

	connect(w.win, "delete-event", func(_, _, _ uintptr) uintptr {
		if w.onClose != nil && w.onClose() {
			return 1 // stay
		}
		return 0
	})
	connect(w.win, "destroy", func(_, _ uintptr) { gtk.mainQuit() })
	connect(w.win, "window-state-event", func(_, ev, _ uintptr) uintptr {
		e := *(**struct { // GdkEventWindowState
			kind    int32
			window  uintptr
			sent    int8
			changed uint32
			state   uint32
		})(unsafe.Pointer(&ev))
		if e.changed&e.state&stateIconified != 0 {
			if w.toTray {
				w.Close()
			} else if w.corner {
				dispatch(func() { gtk.windowDeiconify(w.win) })
				w.Tuck(true)
			}
		}
		return 0
	})
	connect(w.view, "web-process-terminated", func(_, why, _ uintptr) {
		log.Printf("the page's process ended, reason %d", int32(why))
		os.Exit(1)
	})
	gtk.webViewLoad(w.view, o.URL)
	gtk.widgetShowAll(w.win)
	gtk.widgetGrabFocus(w.view)
	fixSignals()
	go func() {
		for _, d := range []time.Duration{time.Second, 4 * time.Second, 30 * time.Second} {
			time.Sleep(d)
			dispatch(fixSignals)
		}
	}()
	return w, nil
}

// OnClose has f called when the user closes the window. If f returns true the
// window stays. Call it once, before Run.
func (w *Window) OnClose(f func() bool) { w.onClose = f }

// Run shows the window until it is closed.
func (w *Window) Run() { gtk.main() }

// Close closes the window from any goroutine.
func (w *Window) Close() {
	dispatch(func() {
		if w.win != 0 {
			win := w.win
			w.win = 0
			gtk.widgetDestroy(win)
		}
	})
}

// do runs f on the main thread while there is a window.
func (w *Window) do(f func()) {
	dispatch(func() {
		if w.win != 0 {
			f()
		}
	})
}

// SetMode changes how the window fills the monitor it is on, from any
// goroutine.
func (w *Window) SetMode(mode string) {
	w.do(func() {
		switch mode {
		case ModeMin:
			gtk.windowIconify(w.win)
			return
		case ModeFull:
			gtk.windowFullscreen(w.win)
			w.full = true
			return
		}
		if w.full {
			gtk.windowUnfullscreen(w.win)
			w.full = false
		}
		if mode == ModeMax {
			gtk.windowMaximize(w.win)
		} else {
			gtk.windowUnmaximize(w.win)
		}
	})
}

// Show brings the window to the front, from any goroutine.
func (w *Window) Show() {
	w.Tuck(false)
	w.do(func() {
		gtk.windowDeiconify(w.win)
		// Window managers ignore requests that seem older than what the user
		// did last.
		if g := gtk.widgetGetWindow(w.win); g != 0 {
			gtk.windowPresentWithTime(w.win, gtk.x11GetServerTime(g))
		}
	})
}

// Raise puts the window above the others without taking the keyboard, which
// may be in use by someone typing from the other machine.
func (w *Window) Raise() {
	if w.corner {
		return // always above, unless put away on purpose
	}
	w.do(func() {
		if g := gtk.widgetGetWindow(w.win); g != 0 {
			gtk.gdkWindowRaise(g)
		}
	})
}

// Tuck puts a corner window away, leaving a tab at the right edge of the
// screen, or brings it back. The page follows by its width. Any goroutine.
func (w *Window) Tuck(away bool) {
	if !w.corner {
		return
	}
	w.do(func() {
		if away == w.tucked {
			return
		}
		w.tucked = away
		work := workarea(w.win)
		if away {
			gtk.windowGetPosition(w.win, &w.open.X, &w.open.Y)
			gtk.windowGetSize(w.win, &w.open.W, &w.open.H)
			gtk.widgetSetSizeRequest(w.view, 1, 1)
			gtk.windowSetDecorated(w.win, 0)
			gtk.windowResize(w.win, 28, 92)
			gtk.windowMove(w.win, work.X+work.W-28, work.Y+(work.H-92)/2)
			return
		}
		r := w.open
		gtk.windowSetDecorated(w.win, 1)
		gtk.widgetSetSizeRequest(w.view, w.least[0], w.least[1])
		gtk.windowResize(w.win, r.W, r.H)
		// The screen may have become smaller meanwhile.
		gtk.windowMove(w.win, min(r.X, work.X+work.W-r.W), min(r.Y, work.Y+work.H-r.H))
	})
}

// CloseTucked closes the window if only its tab is left.
func (w *Window) CloseTucked() {
	w.do(func() {
		if w.tucked {
			w.Close()
		}
	})
}
