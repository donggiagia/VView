package ui

import (
	"encoding/binary"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"vview/internal/i18n"
)

var (
	pTaskDialog = comctl32.NewProc("TaskDialogIndirect")
	pSaveName   = windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetSaveFileNameW")
	pModule     = kernel32.NewProc("GetModuleHandleW")
)

// SaveRequest is a file someone offers.
type SaveRequest struct {
	From, Name, Size string
	Dir              string // where to start looking
}

// SaveAnswer is what was decided. Without a Path the file is not wanted.
type SaveAnswer struct {
	Path    string
	Replace bool // the file at Path may be overwritten
	Rest    bool // the same goes for the files that follow
}

const (
	idYes, idNo = 100, 2 // no is also what Esc and the X mean

	// settle is how long the question ignores answers after it appears, so
	// that someone typing at that moment does not answer it unread.
	settle = 600 * time.Millisecond
)

var saving struct { // callbacks cannot carry a pointer safely
	req   SaveRequest
	out   SaveAnswer
	since time.Time
}

var onSaveDialog = windows.NewCallback(func(h, m, w, l, _ uintptr) uintptr {
	const created, clicked = 0, 2
	switch m {
	case created:
		saving.since = time.Now()
		pSetWindowPos.Call(h, ^uintptr(0), 0, 0, 0, 0, 0x3) // topmost; NOSIZE|NOMOVE
	case clicked:
		if time.Since(saving.since) < settle {
			return 1 // stay
		}
		if w == idYes && !choosePlace(h) {
			return 1 // back to the question
		}
	}
	return 0
})

// AskSave asks whether to take a file and where to put it. It must be called
// on the main thread.
func AskSave(r SaveRequest) SaveAnswer {
	saving.req, saving.out = r, SaveAnswer{}
	question := i18n.T("Nhận file từ máy {0}?", r.From)
	what := r.Name + "\n" + r.Size
	if pTaskDialog.Find() != nil {
		if Ask(question+"\n\n"+what, false) {
			choosePlace(0)
		}
		return saving.out
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	str := func(s string) uint64 {
		u, err := windows.UTF16FromString(s)
		if err != nil {
			u = []uint16{0}
		}
		pin.Pin(&u[0])
		return uint64(uintptr(unsafe.Pointer(&u[0])))
	}
	// Both structures are packed, unlike anything Go would lay out.
	buttons := new([24]byte)
	pin.Pin(buttons)
	for i, b := range []struct {
		id   uint32
		text string
	}{{idYes, i18n.T("Nhận và chọn chỗ lưu…")}, {idNo, i18n.T("Không nhận")}} {
		binary.LittleEndian.PutUint32(buttons[i*12:], b.id)
		binary.LittleEndian.PutUint64(buttons[i*12+4:], str(b.text))
	}
	inst, _, _ := pModule.Call(0)
	c := new([160]byte) // TASKDIALOGCONFIG
	u32 := func(at int, v uint32) { binary.LittleEndian.PutUint32(c[at:], v) }
	u64 := func(at int, v uint64) { binary.LittleEndian.PutUint64(c[at:], v) }
	u32(0, uint32(len(c)))
	u64(12, uint64(inst))
	u32(20, 0x8|0x1000000) // ALLOW_DIALOG_CANCELLATION|SIZE_TO_CONTENT
	u64(28, str("VView"))
	u64(36, 1) // the program's icon
	u64(44, str(question))
	u64(52, str(what))
	u32(60, 2)
	u64(64, uint64(uintptr(unsafe.Pointer(buttons))))
	u32(72, idNo)
	u64(92, str(i18n.T("Không hỏi lại với các file gửi tiếp trong phiên này")))
	u64(140, uint64(onSaveDialog))
	var pressed, rest int32
	pTaskDialog.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&pressed)), 0, uintptr(unsafe.Pointer(&rest)))
	saving.out.Rest = rest != 0
	return saving.out
}

type openFileName struct { // OPENFILENAMEW
	size                 uint32
	owner, inst          uintptr
	filter, customFilter *uint16
	maxCustom, filterNo  uint32
	file                 *uint16
	maxFile              uint32
	fileTitle            *uint16
	maxTitle             uint32
	dir, title           *uint16
	flags                uint32
	offset, extension    uint16
	defExt               *uint16
	data, hook           uintptr
	template             *uint16
	reserved             uintptr
	reserved2, flagsEx   uint32
}

// choosePlace lets the user pick a folder and a name.
func choosePlace(owner uintptr) bool {
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	r := saving.req
	str := func(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
	filter := append(windows.StringToUTF16(i18n.T("Tất cả file")), windows.StringToUTF16("*.*")...)
	filter = append(filter, 0)
	file := make([]uint16, 32<<10)
	dir := filepath.Clean(r.Dir)
	put(file, filepath.Join(dir, r.Name))
	const overwritePrompt, hideReadOnly, noChangeDir, pathMustExist, explorer, noRecent = 0x2, 0x4, 0x8, 0x800, 0x80000, 0x2000000
	o := openFileName{owner: owner, filter: &filter[0], filterNo: 1, file: &file[0], maxFile: uint32(len(file)),
		dir: str(dir), title: str(i18n.T("Lưu file vào đâu?")),
		flags: overwritePrompt | hideReadOnly | noChangeDir | pathMustExist | explorer | noRecent}
	o.size = uint32(unsafe.Sizeof(o))
	if ok, _, _ := pSaveName.Call(uintptr(unsafe.Pointer(&o))); ok == 0 {
		return false
	}
	saving.out.Path, saving.out.Replace = chosen(windows.UTF16ToString(file), r.Name)
	return true
}

// chosen makes sure a file keeps the ending it came with: where Windows hides
// known endings, the dialog may give the name back without it. Overwriting
// was then agreed to for another name, so it is not allowed.
func chosen(path, name string) (string, bool) {
	ext := filepath.Ext(name)
	if ext != "" && strings.EqualFold(filepath.Base(path)+ext, name) {
		return path + ext, false
	}
	return path, true
}
