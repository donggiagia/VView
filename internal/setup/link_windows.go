package setup

import (
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var pCoCreate = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

// object is any COM object: a pointer to its table of methods.
type object struct{ methods *[32]uintptr }

func (o *object) call(method int, args ...uintptr) error {
	all := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	if r, _, _ := syscall.SyscallN(o.methods[method], all...); int32(r) < 0 {
		return windows.Errno(r)
	}
	return nil
}

var (
	clsidShellLink  = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink    = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile  = windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	release, asking = 2, 0 // methods of every object
)

// link writes a shortcut to a program.
func link(file, exe string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	var l, f *object
	const inProcess = 1
	if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&l))); int32(r) < 0 {
		return windows.Errno(r)
	}
	defer l.call(release)
	const setDescription, setFolder, setIcon, setPath = 7, 9, 17, 20
	for _, s := range []struct {
		method int
		text   string
	}{{setPath, exe}, {setFolder, filepath.Dir(exe)}, {setDescription, "VView"}, {setIcon, exe}} {
		p, err := windows.UTF16PtrFromString(s.text)
		if err != nil {
			return err
		}
		if err := l.call(s.method, uintptr(unsafe.Pointer(p)), 0); err != nil {
			return err
		}
	}
	if err := l.call(asking, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&f))); err != nil {
		return err
	}
	defer f.call(release)
	p, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	const save = 6
	return f.call(save, uintptr(unsafe.Pointer(p)), 1)
}
