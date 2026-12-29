package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"runtime"
	"strconv"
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
			ex, _, _ := user.NewProc("GetWindowLongPtrW").Call(w, ^uintptr(19))
			icon, _, _ := user.NewProc("IsIconic").Call(w)
			style, _, _ := user.NewProc("GetWindowLongPtrW").Call(w, ^uintptr(15))
			fmt.Printf("%q at %d,%d size %dx%d%s%s%s%s\n", title, r[0], r[1], r[2]-r[0], r[3]-r[1],
				map[bool]string{true: " not in taskbar"}[ex&0x80 != 0], map[bool]string{true: " topmost"}[ex&8 != 0], map[bool]string{true: " minimized"}[icon != 0],
				map[bool]string{true: " without a minimize button"}[style&0x20000 == 0]) // the taskbar goes by that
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
		case what == "press" || what == "save": // answer the question about a file, then the file dialog
			c := make([]uint16, 20)
			user.NewProc("GetClassNameW").Call(w, uintptr(unsafe.Pointer(&c[0])), 20)
			if windows.UTF16ToString(c) != "#32770" {
				break
			}
			if what == "press" && title == "VView" {
				n, _ := strconv.Atoi(args[0])
				if len(args) > 1 { // tick the box first
					post.Call(w, 0x471, 1, 0) // TDM_CLICK_VERIFICATION
				}
				post.Call(w, 0x466, uintptr(n), 0) // TDM_CLICK_BUTTON
				fmt.Println("pressed", n)
			}
			if what == "save" && title != "VView" {
				post.Call(w, 0x111, 1, 0)
				fmt.Println("saved in", title)
			}
		case what == "shot" && title == args[0]:
			check(picture(w, args[1]))
		case what == "minimize" && title == strings.Join(args, " "):
			post.Call(w, 0x112, 0xF020, 0)
			fmt.Println("minimized", title)
		case what == "restore" && title == strings.Join(args, " "):
			post.Call(w, 0x112, 0xF120, 0) // as a click in the taskbar does
		}
		return 1
	}), 0)
}

// picture saves what a window looks like, which works where nothing is shown.
func picture(w uintptr, file string) error {
	user, gdi := windows.NewLazySystemDLL("user32.dll"), windows.NewLazySystemDLL("gdi32.dll")
	var r [4]int32
	user.NewProc("GetWindowRect").Call(w, uintptr(unsafe.Pointer(&r)))
	wd, ht := int(r[2]-r[0]), int(r[3]-r[1])
	dc, _, _ := user.NewProc("GetDC").Call(0)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(wd), uintptr(ht))
	gdi.NewProc("SelectObject").Call(mem, bmp)
	user.NewProc("PrintWindow").Call(w, mem, 2)
	head := struct {
		size          uint32
		w, h          int32
		planes, bits  uint16
		compress, len uint32
		rest          [4]uint32
	}{size: 40, w: int32(wd), h: int32(-ht), planes: 1, bits: 32}
	img := image.NewRGBA(image.Rect(0, 0, wd, ht))
	gdi.NewProc("GetDIBits").Call(mem, bmp, 0, uintptr(ht), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&head)), 0)
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
