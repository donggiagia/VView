package ui

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"vview/internal/i18n"
)

var (
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassEx  = user32.NewProc("RegisterClassExW")
	pCreateWindowEx   = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pGetMessage       = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pPostMessage      = user32.NewProc("PostMessageW")
	pSendMessage      = user32.NewProc("SendMessageW")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pSystemParameters = user32.NewProc("SystemParametersInfoW")
	pBeginPaint       = user32.NewProc("BeginPaint")
	pEndPaint         = user32.NewProc("EndPaint")
	pFillRect         = user32.NewProc("FillRect")
	pDrawText         = user32.NewProc("DrawTextW")
	pInvalidateRect   = user32.NewProc("InvalidateRect")
	pLoadCursor       = user32.NewProc("LoadCursorW")
	pSetTimer         = user32.NewProc("SetTimer")
	pKillTimer        = user32.NewProc("KillTimer")
	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pCreateFont       = gdi32.NewProc("CreateFontW")
	pSelectObject     = gdi32.NewProc("SelectObject")
	pSetTextColor     = gdi32.NewProc("SetTextColor")
	pSetBkMode        = gdi32.NewProc("SetBkMode")
	pGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	pSetWindowText    = user32.NewProc("SetWindowTextW")
)

type rect struct{ L, T, R, B int32 }

type paintStruct struct {
	hdc   uintptr
	erase int32
	r     rect
	_     [40]byte
}

type wndClass struct {
	size, style            uint32
	proc                   uintptr
	clsExtra, wndExtra     int32
	inst, icon, cursor, bg uintptr
	menu, name             *uint16
	iconSm                 uintptr
}

type msg struct {
	hwnd uintptr
	id   uint32
	w, l uintptr
	time uint32
	x, y int32
}

const (
	bannerW = 560
	bannerB = 212 // the part taken by the buttons
)

const (
	wmPaint, wmClose, wmCommand, wmTimer, wmNCHitTest, wmSetFont = 0x0F, 0x10, 0x111, 0x113, 0x84, 0x30
	wmShow, wmHide                                               = 0x8001, 0x8002
)

// Banner is the small always-on-top notice shown while someone controls
// this machine. It has no way to be hidden by the user, only to disconnect.
type Banner struct {
	hwnd uintptr
	font uintptr
	bg   uintptr
	off  func()
	chat func()
	mu   sync.Mutex
	text string
	btns [2]uintptr
}

var theBanner *Banner // window procedures cannot carry a pointer safely

var bannerProc = windows.NewCallback(func(h, m, w, l uintptr) uintptr {
	b := theBanner
	switch m {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := pBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		d := int32(dpi())
		r := rect{0, 0, bannerW * d / 96, 46 * d / 96}
		pFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), b.bg)
		pSelectObject.Call(dc, b.font)
		pSetBkMode.Call(dc, 1)
		pSetTextColor.Call(dc, 0xFFFFFF)
		b.mu.Lock()
		t, _ := windows.UTF16FromString(b.text)
		b.mu.Unlock()
		r.L, r.R = 14*d/96, (bannerW-bannerB)*d/96
		pDrawText.Call(dc, uintptr(unsafe.Pointer(&t[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x8024) // VCENTER|SINGLELINE|END_ELLIPSIS
		pEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmCommand:
		if w&0xFFFF == 2 {
			go b.chat()
		} else {
			go b.off()
		}
		return 0
	case wmClose:
		return 0
	case wmNCHitTest:
		r, _, _ := pDefWindowProc.Call(h, m, w, l)
		if r == 1 { // client area: let it be dragged
			return 2
		}
		return r
	case wmShow:
		b.place()
		pSetTimer.Call(h, 1, 2000, 0)
		return 0
	case wmTimer:
		// Another topmost window may have covered us.
		pSetWindowPos.Call(h, ^uintptr(0), 0, 0, 0, 0, 0x13|0x40) // NOSIZE|NOMOVE|NOACTIVATE|SHOWWINDOW
		return 0
	case wmHide:
		pKillTimer.Call(h, 1)
		pShowWindow.Call(h, 0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(h, m, w, l)
	return r
})

func (b *Banner) place() {
	d := int32(dpi())
	w, h := bannerW*d/96, 46*d/96
	var work rect
	pSystemParameters.Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	pSetWindowPos.Call(b.hwnd, ^uintptr(0), uintptr(work.R-w-12), uintptr(work.B-h-12), uintptr(w), uintptr(h), 0x10|0x40)
	pInvalidateRect.Call(b.hwnd, 0, 1)
}

// NewBanner creates the notice, hidden. Its buttons call
// disconnect and chat.
func NewBanner(disconnect, chat func()) *Banner {
	b := &Banner{off: disconnect, chat: chat}
	theBanner = b
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		str := func(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
		inst, _, _ := pGetModuleHandle.Call(0)
		cur, _, _ := pLoadCursor.Call(0, 32512)
		b.bg, _, _ = pCreateSolidBrush.Call(0x1A1AB4) // BGR
		d := dpi()
		b.font, _, _ = pCreateFont.Call(uintptr(-15*d/96), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(str("Segoe UI"))))
		wc := wndClass{proc: bannerProc, inst: inst, cursor: cur, bg: b.bg, name: str("VViewBanner")}
		wc.size = uint32(unsafe.Sizeof(wc))
		pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
		const topmostToolNoActivate = 0x8 | 0x80 | 0x08000000
		b.hwnd, _, _ = pCreateWindowEx.Call(topmostToolNoActivate, uintptr(unsafe.Pointer(wc.name)),
			uintptr(unsafe.Pointer(str("VView"))), 0x80000000, 0, 0, 10, 10, 0, 0, inst, 0)
		for i := range b.btns { // command 1 disconnects, 2 opens the chat
			b.btns[i], _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(str("BUTTON"))), 0,
				0x50000000, uintptr((bannerW-122-i*78)*d/96), uintptr(9*d/96), uintptr((110-i*40)*d/96), uintptr(28*d/96), b.hwnd, uintptr(i+1), inst, 0)
			pSendMessage.Call(b.btns[i], wmSetFont, b.font, 1)
		}
		b.Relabel()
		close(ready)
		var m msg
		for {
			if r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
				return
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	<-ready
	return b
}

// Relabel puts the buttons into the current language.
func (b *Banner) Relabel() {
	for i, text := range []string{i18n.T("Ngắt"), i18n.T("Chat")} {
		p, _ := windows.UTF16PtrFromString(text)
		pSetWindowText.Call(b.btns[i], uintptr(unsafe.Pointer(p)))
	}
}

// Show displays text.
func (b *Banner) Show(text string) {
	b.mu.Lock()
	b.text = text
	b.mu.Unlock()
	pPostMessage.Call(b.hwnd, wmShow, 0, 0)
}

// Hide removes the notice.
func (b *Banner) Hide() { pPostMessage.Call(b.hwnd, wmHide, 0, 0) }
