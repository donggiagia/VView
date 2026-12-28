package desktop

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32             = windows.NewLazySystemDLL("ole32.dll")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidDesktopWallpaper = windows.GUID{Data1: 0xC2CF3110, Data2: 0x460E, Data3: 0x4fc1, Data4: [8]byte{0xB9, 0xD0, 0x8A, 0x1C, 0x0C, 0x9C, 0xC4, 0xBD}}
	iidIDesktopWallpaper  = windows.GUID{Data1: 0xB92B56A9, Data2: 0x8B55, Data3: 0x4E14, Data4: [8]byte{0x9A, 0x89, 0x01, 0x99, 0xBB, 0xB6, 0xF9, 0x3B}}
)

// Places in the table of IDesktopWallpaper.
const (
	wpRelease   = 2
	wpGetStatus = 17
	wpEnable    = 18
)

// withWallpaper runs f with a way to call IDesktopWallpaper.
func withWallpaper(f func(call func(method int, arg uintptr) uintptr) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil || err == syscall.Errno(1) { // S_FALSE: already done
		defer windows.CoUninitialize()
	}
	var obj **[19]uintptr
	const inprocOrLocal = 1 | 4
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidDesktopWallpaper)), 0, inprocOrLocal,
		uintptr(unsafe.Pointer(&iidIDesktopWallpaper)), uintptr(unsafe.Pointer(&obj))); int32(hr) < 0 || obj == nil {
		return fmt.Errorf("desktop wallpaper: %#x", uint32(hr))
	}
	call := func(m int, arg uintptr) uintptr {
		hr, _, _ := syscall.SyscallN((*obj)[m], uintptr(unsafe.Pointer(obj)), arg)
		return hr
	}
	defer call(wpRelease, 0)
	return f(call)
}

// Wallpaper says whether the desktop shows its background picture.
func Wallpaper() (on bool, err error) {
	err = withWallpaper(func(call func(int, uintptr) uintptr) error {
		var st uint32
		if hr := call(wpGetStatus, uintptr(unsafe.Pointer(&st))); int32(hr) < 0 {
			return fmt.Errorf("wallpaper status: %#x", uint32(hr))
		}
		on = st&1 != 0 // DSS_ENABLED
		return nil
	})
	return
}

// ShowWallpaper switches the background picture on or off. Which picture it is,
// or which slide show, stays as it was set.
func ShowWallpaper(on bool, _ string) error {
	return withWallpaper(func(call func(int, uintptr) uintptr) error {
		arg := uintptr(0)
		if on {
			arg = 1
		}
		if hr := call(wpEnable, arg); int32(hr) < 0 {
			return fmt.Errorf("wallpaper: %#x", uint32(hr))
		}
		return nil
	})
}
