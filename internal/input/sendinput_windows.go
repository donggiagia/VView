package input

import (
	"errors"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"vview/internal/screen"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	pSendInput        = user32.NewProc("SendInput")
	pGetSystemMetrics = user32.NewProc("GetSystemMetrics")
)

// ErrRefused means Windows blocked the input, usually because a program
// running as administrator is in front.
var ErrRefused = errors.New("input refused by Windows")

const (
	typeMouse, typeKey = 0, 1

	mMove, mAbsolute, mVirtual = 0x0001, 0x8000, 0x4000
	mWheel, mHWheel            = 0x0800, 0x1000
	mXDown, mXUp               = 0x0080, 0x0100

	kExtended, kUp, kUnicode, kScan = 0x0001, 0x0002, 0x0004, 0x0008
)

type mouseInput struct {
	typ         uint32
	_           uint32
	dx, dy      int32
	data, flags uint32
	time        uint32
	_           uint32
	extra       uintptr
}

type keyInput struct {
	typ      uint32
	_        uint32
	vk, scan uint16
	flags    uint32
	time     uint32
	_        uint32
	extra    uintptr
	_        [8]byte
}

type system struct{}

// System sends events to Windows.
func System() Sink { return system{} }

func send(p unsafe.Pointer) error {
	if n, _, _ := pSendInput.Call(1, uintptr(p), unsafe.Sizeof(mouseInput{})); n != 1 {
		return ErrRefused
	}
	return nil
}

func metric(i uintptr) int { v, _, _ := pGetSystemMetrics.Call(i); return int(int32(v)) }

func moveTo(x, y float64, m screen.Monitor) error {
	vx, vy, vw, vh := metric(76), metric(77), metric(78), metric(79)
	px := m.X + int(x*float64(m.W-1)+0.5) - vx
	py := m.Y + int(y*float64(m.H-1)+0.5) - vy
	// Aim at the middle of the pixel in Windows' 0..65535 grid.
	return send(unsafe.Pointer(&mouseInput{typ: typeMouse,
		dx: int32((px*65536 + 32768) / max(vw, 1)), dy: int32((py*65536 + 32768) / max(vh, 1)),
		flags: mMove | mAbsolute | mVirtual}))
}

func (system) Apply(e Event, m screen.Monitor) error {
	switch e.T {
	case Move:
		return moveTo(e.X, e.Y, m)
	case Button:
		if e.X >= 0 {
			if err := moveTo(e.X, e.Y, m); err != nil {
				return err
			}
		}
		var f, data uint32
		switch e.B {
		case 0, 1, 2:
			f = [3]uint32{0x0002, 0x0020, 0x0008}[e.B]
			if !e.Down {
				f <<= 1
			}
		case 3, 4:
			f, data = mXDown, uint32(e.B-2)
			if !e.Down {
				f = mXUp
			}
		}
		return send(unsafe.Pointer(&mouseInput{typ: typeMouse, flags: f, data: data}))
	case Wheel:
		if e.DY != 0 {
			if err := send(unsafe.Pointer(&mouseInput{typ: typeMouse, flags: mWheel, data: uint32(int32(-e.DY))})); err != nil {
				return err
			}
		}
		if e.DX != 0 {
			return send(unsafe.Pointer(&mouseInput{typ: typeMouse, flags: mHWheel, data: uint32(int32(e.DX))}))
		}
	case Key:
		sc := scancodes[e.Code]
		f := uint32(kScan)
		if sc&ext != 0 {
			f |= kExtended
		}
		if !e.Down {
			f |= kUp
		}
		return send(unsafe.Pointer(&keyInput{typ: typeKey, scan: sc & 0xff, flags: f}))
	case Text:
		for _, u := range utf16.Encode([]rune(e.S)) {
			for _, f := range []uint32{kUnicode, kUnicode | kUp} {
				if err := send(unsafe.Pointer(&keyInput{typ: typeKey, scan: u, flags: f})); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
