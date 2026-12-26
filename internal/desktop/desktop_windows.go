// Package desktop follows the desktop that people see: their own, or the
// separate one Windows shows for sign-in, the lock screen and UAC.
package desktop

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	pOpenInputDesktop = user32.NewProc("OpenInputDesktop")
	pSetThreadDesktop = user32.NewProc("SetThreadDesktop")
	pCloseDesktop     = user32.NewProc("CloseDesktop")
	pGetUserObjInfo   = user32.NewProc("GetUserObjectInformationW")
)

// ErrDenied means the desktop now on screen is closed to this program.
var ErrDenied = errors.New("desktop not accessible")

// Follower keeps one thread on the visible desktop. The thread must be locked
// to its goroutine, own no window, and never be unlocked again.
type Follower struct {
	h    uintptr
	name string
}

func nameOf(h uintptr) string {
	var b [128]uint16
	const uoiName = 2
	if r, _, _ := pGetUserObjInfo.Call(h, uoiName, uintptr(unsafe.Pointer(&b[0])), unsafe.Sizeof(b), 0); r == 0 {
		return ""
	}
	return windows.UTF16ToString(b[:])
}

// Sync moves the thread if another desktop came up, and says whether it did.
func (f *Follower) Sync() (bool, error) {
	h, _, _ := pOpenInputDesktop.Call(0, 0, windows.MAXIMUM_ALLOWED)
	if h == 0 {
		return false, ErrDenied
	}
	name := nameOf(h)
	if name == f.name && f.h != 0 {
		pCloseDesktop.Call(h)
		return false, nil
	}
	if r, _, _ := pSetThreadDesktop.Call(h); r == 0 {
		pCloseDesktop.Call(h)
		return false, ErrDenied
	}
	if f.h != 0 {
		pCloseDesktop.Call(f.h)
	}
	f.h, f.name = h, name
	return true, nil
}

// Name is the desktop the thread is on, such as "Default" or "Winlogon".
func (f *Follower) Name() string { return f.name }
