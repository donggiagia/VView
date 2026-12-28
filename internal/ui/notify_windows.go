package ui

import (
	_ "embed"
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Icon is the tray icon.
//
//go:embed icon.ico
var Icon []byte

// IconLive is the tray icon while someone controls this machine.
//
//go:embed icon-live.ico
var IconLive []byte

var (
	pFindWindowEx = user32.NewProc("FindWindowExW")
	pShellNotify  = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
)

type notifyData struct { // NOTIFYICONDATAW
	size                uint32
	wnd                 uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                windows.GUID
	balloonIcon         uintptr
}

// Notify shows a notification at VView's tray icon.
func Notify(title, text string) error {
	// The tray package keeps its window to itself, but it is easy to find.
	class, _ := windows.UTF16PtrFromString("SystrayClass")
	var h uintptr
	for {
		if h, _, _ = pFindWindowEx.Call(0, h, uintptr(unsafe.Pointer(class)), 0); h == 0 {
			return errors.New("no tray icon")
		}
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if pid == uint32(os.Getpid()) {
			break
		}
	}
	const nifInfo, niifUser, nimModify = 0x10, 4, 1
	d := notifyData{wnd: h, id: 100, flags: nifInfo, infoFlags: niifUser}
	d.size = uint32(unsafe.Sizeof(d))
	put(d.title[:], title)
	put(d.info[:], text)
	if r, _, err := pShellNotify.Call(nimModify, uintptr(unsafe.Pointer(&d))); r == 0 {
		return err
	}
	return nil
}

// put copies what fits, and always a final zero.
func put(to []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	copy(to[:len(to)-1], u)
}
