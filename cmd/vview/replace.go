package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"vview/internal/i18n"
	"vview/internal/secret"
	"vview/internal/ui"
)

// Opening a newer vview.exe while an older one sits in the notification area
// has to end in the newer one running. Older versions know nothing of this,
// so it is all done from here: every VView process keeps the log of its data
// folder open, and Windows can say who has a file open.

var (
	rstrtmgr         = windows.NewLazySystemDLL("rstrtmgr.dll")
	pRmStartSession  = rstrtmgr.NewProc("RmStartSession")
	pRmRegister      = rstrtmgr.NewProc("RmRegisterResources")
	pRmGetList       = rstrtmgr.NewProc("RmGetList")
	pRmEndSession    = rstrtmgr.NewProc("RmEndSession")
	pGetFileVersionI = windows.NewLazySystemDLL("version.dll").NewProc("GetFileVersionInfoW")
)

// rmProcess is RM_PROCESS_INFO.
type rmProcess struct {
	pid         uint32
	start       windows.Filetime
	app         [256]uint16
	service     [64]uint16
	kind        uint32
	status      uint32
	session     uint32
	restartable int32
}

// using lists the processes that have one of the files open.
func using(files ...string) ([]rmProcess, error) {
	var h uint32
	var key [33]uint16
	if r, _, _ := pRmStartSession.Call(uintptr(unsafe.Pointer(&h)), 0, uintptr(unsafe.Pointer(&key[0]))); r != 0 {
		return nil, windows.Errno(r)
	}
	defer pRmEndSession.Call(uintptr(h))
	var names []*uint16
	for _, f := range files {
		if _, err := os.Stat(f); err == nil {
			p, _ := windows.UTF16PtrFromString(f)
			names = append(names, p)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	if r, _, _ := pRmRegister.Call(uintptr(h), uintptr(len(names)), uintptr(unsafe.Pointer(&names[0])), 0, 0, 0, 0); r != 0 {
		return nil, windows.Errno(r)
	}
	list := make([]rmProcess, 16)
	for {
		need, n, why := uint32(0), uint32(len(list)), uint32(0)
		r, _, _ := pRmGetList.Call(uintptr(h), uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&n)),
			uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&why)))
		switch windows.Errno(r) {
		case 0:
			return list[:n], nil
		case windows.ERROR_MORE_DATA:
			list = make([]rmProcess, need+4)
		default:
			return nil, windows.Errno(r)
		}
	}
}

type version uint64 // the four parts of a Windows file version

func (v version) String() string {
	return fmt.Sprintf("%d.%d.%d", v>>48, v>>32&0xffff, v>>16&0xffff)
}

// versionOf reads the version of a VView executable, and nothing else's.
func versionOf(exe string) (version, bool) {
	size, err := windows.GetFileVersionInfoSize(exe, nil)
	if err != nil || size == 0 {
		return 0, false
	}
	b := make([]byte, size)
	p, _ := windows.UTF16PtrFromString(exe)
	if r, _, _ := pGetFileVersionI.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(size), uintptr(unsafe.Pointer(&b[0]))); r == 0 {
		return 0, false
	}
	block := unsafe.Pointer(&b[0])
	var at unsafe.Pointer
	var n uint32
	if windows.VerQueryValue(block, `\VarFileInfo\Translation`, unsafe.Pointer(&at), &n) != nil || n < 4 {
		return 0, false
	}
	tr := *(*[2]uint16)(at)
	if windows.VerQueryValue(block, fmt.Sprintf(`\StringFileInfo\%04x%04x\ProductName`, tr[0], tr[1]), unsafe.Pointer(&at), &n) != nil ||
		n == 0 || windows.UTF16PtrToString((*uint16)(at)) != "VView" {
		return 0, false
	}
	if windows.VerQueryValue(block, `\`, unsafe.Pointer(&at), &n) != nil || n < uint32(unsafe.Sizeof(windows.VS_FIXEDFILEINFO{})) {
		return 0, false
	}
	f := (*windows.VS_FIXEDFILEINFO)(at)
	return version(f.FileVersionMS)<<32 | version(f.FileVersionLS), true
}

type running struct {
	h   windows.Handle // 0 if we may not stop it
	ver version
}

// others are the VView processes of this data folder, without this one.
func others(dir string) (all []running) {
	log := filepath.Join(dir, "vview.log")
	list, err := using(log, log+".old")
	if err != nil {
		return nil
	}
	for _, p := range list {
		if p.pid == uint32(os.Getpid()) {
			continue
		}
		q, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.pid)
		if err != nil {
			continue
		}
		var b [windows.MAX_LONG_PATH]uint16
		n := uint32(len(b))
		var start, x windows.Filetime
		if windows.GetProcessTimes(q, &start, &x, &x, &x) == nil && start == p.start &&
			windows.QueryFullProcessImageName(q, 0, &b[0], &n) == nil {
			if v, ok := versionOf(windows.UTF16ToString(b[:n])); ok {
				h, _ := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, p.pid)
				all = append(all, running{h, v})
			}
		}
		windows.CloseHandle(q)
	}
	return all
}

func release(all []running) {
	for _, p := range all {
		if p.h != 0 {
			windows.CloseHandle(p.h)
		}
	}
}

// replaceOlder offers to put this version in the place of an older one that
// is running, and reports whether the place is now free and claimed. asked
// says whether the person has been given an answer already.
func replaceOlder(dir string) (claimed, asked bool) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	mine, ok := versionOf(exe)
	all := others(dir)
	defer func() { release(all) }()
	old := mine
	for _, p := range all {
		old = min(old, p.ver)
	}
	if !ok || old == mine {
		return
	}
	lang := "vi" // what versions without a choice of language spoke
	if st, err := secret.Open(dir); err == nil && st.Settings().Lang != "" {
		lang = st.Settings().Lang
	}
	i18n.Set(lang)
	if !ui.Ask(i18n.T("VView {0} đang chạy trên máy này. Chuyển sang bản {1}?\n\nID, mật khẩu và các máy đã lưu được giữ nguyên. Kết nối đang mở sẽ bị ngắt.", old.String(), mine.String())) {
		return // its window comes up instead
	}
	log.Printf("replacing version %v with %v", old, mine)
	// The processes look after each other, so all of them go at once, again
	// if one had just been started. The password survives, as after a crash.
	for range 10 {
		for _, p := range all {
			if p.h != 0 {
				windows.TerminateProcess(p.h, 1)
			}
		}
		for _, p := range all {
			if p.h != 0 {
				windows.WaitForSingleObject(p.h, 2000)
			}
		}
		if claim("supervisor", dir) {
			return true, true
		}
		time.Sleep(300 * time.Millisecond)
		release(all)
		all = others(dir)
	}
	ui.Alert("Không tắt được bản VView cũ. Bấm chuột phải vào biểu tượng VView ở khay hệ thống, chọn Thoát, rồi mở lại bản mới")
	return false, true
}
