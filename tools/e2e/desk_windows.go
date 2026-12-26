package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// desk works with a desktop that is never shown. Windows opened there cannot
// cover the user's own or take the keyboard.
func desk(name, what string, args []string) {
	user := windows.NewLazySystemDLL("user32.dll")
	runtime.LockOSThread()
	n, _ := windows.UTF16PtrFromString(name)
	h, _, err := user.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(n)), 0, 0, 0, windows.GENERIC_ALL, 0)
	if h == 0 {
		check(err)
	}
	if what == "run" {
		cmd, _ := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
		si := windows.StartupInfo{Desktop: n, Flags: windows.STARTF_USESTDHANDLES,
			StdInput: windows.Handle(os.Stdin.Fd()), StdOutput: windows.Handle(os.Stdout.Fd()), StdErr: windows.Handle(os.Stderr.Fd())}
		for _, f := range []windows.Handle{si.StdInput, si.StdOutput, si.StdErr} {
			windows.SetHandleInformation(f, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
		}
		si.Cb = uint32(unsafe.Sizeof(si))
		var pi windows.ProcessInformation
		check(windows.CreateProcess(nil, cmd, nil, nil, true, 0, nil, nil, &si, &pi))
		fmt.Println("pid", pi.ProcessId)
		windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		return
	}
	if r, _, err := user.NewProc("SetThreadDesktop").Call(h); r == 0 {
		check(err)
	}
	text, visible := user.NewProc("GetWindowTextW"), user.NewProc("IsWindowVisible")
	rect, post := user.NewProc("GetWindowRect"), user.NewProc("PostMessageW")
	user.NewProc("EnumDesktopWindows").Call(h, windows.NewCallback(func(w, _ uintptr) uintptr {
		b := make([]uint16, 200)
		text.Call(w, uintptr(unsafe.Pointer(&b[0])), 200)
		if v, _, _ := visible.Call(w); v == 0 {
			return 1
		}
		title := windows.UTF16ToString(b)
		switch {
		case what == "list":
			var r [4]int32
			rect.Call(w, uintptr(unsafe.Pointer(&r)))
			fmt.Printf("%q at %d,%d size %dx%d\n", title, r[0], r[1], r[2]-r[0], r[3]-r[1])
		case what == "close" && title == strings.Join(args, " "):
			post.Call(w, 0x112, 0xF060, 0)
			fmt.Println("closed", title)
		case what == "yes" || what == "no": // answer a message box
			c := make([]uint16, 20)
			user.NewProc("GetClassNameW").Call(w, uintptr(unsafe.Pointer(&c[0])), 20)
			if windows.UTF16ToString(c) == "#32770" {
				post.Call(w, 0x111, map[string]uintptr{"yes": 6, "no": 7}[what], 0)
				fmt.Println("answered", what)
			}
		case what == "minimize" && title == strings.Join(args, " "):
			post.Call(w, 0x112, 0xF020, 0)
			fmt.Println("minimized", title)
		}
		return 1
	}), 0)
}
