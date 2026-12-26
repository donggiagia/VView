package clip

import (
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pOpen    = user32.NewProc("OpenClipboard")
	pClose   = user32.NewProc("CloseClipboard")
	pEmpty   = user32.NewProc("EmptyClipboard")
	pGetData = user32.NewProc("GetClipboardData")
	pSetData = user32.NewProc("SetClipboardData")
	pHas     = user32.NewProc("IsClipboardFormatAvailable")
	pSeq     = user32.NewProc("GetClipboardSequenceNumber")

	pAlloc  = kernel32.NewProc("GlobalAlloc")
	pFree   = kernel32.NewProc("GlobalFree")
	pLock   = kernel32.NewProc("GlobalLock")
	pUnlock = kernel32.NewProc("GlobalUnlock")
	pSize   = kernel32.NewProc("GlobalSize")
	pMove   = kernel32.NewProc("RtlMoveMemory")
)

const unicodeText = 13

type system struct{}

// System is the Windows clipboard.
func System() Board { return system{} }

func (system) Seq() uint32 { r, _, _ := pSeq.Call(); return uint32(r) }

func with(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for i := 0; ; i++ {
		if r, _, _ := pOpen.Call(0); r != 0 {
			break
		}
		if i == 10 {
			return errors.New("clipboard is busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer pClose.Call()
	return f()
}

func (system) Get() (text string, err error) {
	if r, _, _ := pHas.Call(unicodeText); r == 0 {
		return "", nil
	}
	err = with(func() error {
		h, _, _ := pGetData.Call(unicodeText)
		if h == 0 {
			return nil
		}
		n, _, _ := pSize.Call(h)
		if n < 2 || n > 2*MaxText+2 {
			return nil
		}
		p, _, _ := pLock.Call(h)
		if p == 0 {
			return nil
		}
		defer pUnlock.Call(h)
		buf := make([]uint16, n/2)
		pMove.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(len(buf)*2))
		text = windows.UTF16ToString(buf)
		return nil
	})
	return
}

func (system) Set(text string) error {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	return with(func() error {
		h, _, _ := pAlloc.Call(2, uintptr(len(u)*2))
		if h == 0 {
			return errors.New("out of memory")
		}
		p, _, _ := pLock.Call(h)
		if p == 0 {
			pFree.Call(h)
			return errors.New("GlobalLock failed")
		}
		pMove.Call(p, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
		pUnlock.Call(h)
		pEmpty.Call()
		if r, _, _ := pSetData.Call(unicodeText, h); r == 0 {
			pFree.Call(h)
			return errors.New("SetClipboardData failed")
		}
		return nil
	})
}
