package ui

import (
	"errors"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pShowWindow          = user32.NewProc("ShowWindow")
	pIsIconic            = user32.NewProc("IsIconic")
	pSetDpiCtx           = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	pGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
)

// ErrNoWebView means Microsoft's WebView2 component is missing.
var ErrNoWebView = errors.New("Máy này thiếu Microsoft Edge WebView2 Runtime. Cài từ trang của Microsoft rồi mở lại VView")

// PrepareProcess makes coordinates real pixels on every monitor. Call it
// first, in every process that captures or draws.
func PrepareProcess() {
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

// Window is one WebView2 window. It must be created and run on the main
// thread.
type Window struct{ v webview2.WebView }

// NewWindow opens a page. Sizes are in CSS pixels. A fixed window cannot be
// resized.
func NewWindow(title, url, dataDir string, w, h int, fixed bool) (*Window, error) {
	if ver, err := webviewloader.GetInstalledVersion(); err != nil || ver == "" {
		return nil, ErrNoWebView
	}
	d := dpi()
	metric := func(i uintptr) int { n, _, _ := pGetSystemMetrics.Call(i); return int(n) }
	pw, ph := min(w*d/96, metric(0)-40), min(h*d/96, metric(1)-80)
	v := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: dataDir, AutoFocus: true,
		WindowOptions: webview2.WindowOptions{Title: title, Width: uint(pw), Height: uint(ph), IconId: 1, Center: true}})
	if v == nil {
		return nil, ErrNoWebView
	}
	if fixed {
		v.SetSize(pw, ph, webview2.HintFixed)
	} else {
		v.SetSize(480*d/96, 320*d/96, webview2.HintMin)
	}
	v.Navigate(url)
	return &Window{v}, nil
}

// Run shows the window until it is closed.
func (w *Window) Run() { w.v.Run() }

// Close closes the window from any goroutine.
func (w *Window) Close() { w.v.Destroy() }

// Show brings the window to the front, from any goroutine.
func (w *Window) Show() {
	h := uintptr(w.v.Window())
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE
	}
	pSetForegroundWindow.Call(h)
}

// Alert shows a plain message box.
func Alert(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("VView")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
}
