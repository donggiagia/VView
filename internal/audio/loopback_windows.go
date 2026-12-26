package audio

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32             = windows.NewLazySystemDLL("ole32.dll")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidEnumerator = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidEnumerator   = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidClient       = windows.GUID{Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32, Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidCapture      = windows.GUID{Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0, Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
)

// ErrNoDevice means the machine has nothing to play sound on.
var ErrNoDevice = errors.New("Máy kia không có thiết bị phát âm thanh")

const (
	notFound      = 0x80070490
	streamFlags   = 0x00020000 | 0x80000000 | 0x08000000 // LOOPBACK, AUTOCONVERTPCM, SRC_DEFAULT_QUALITY
	flagSilent    = 2
	bufferLength  = 2000000 // 200 ms in units of 100 ns
	deviceRecheck = 2 * time.Second
)

// object is a COM object: a pointer to a pointer to a table of methods.
type object struct{ table *[32]uintptr }

// The directive below keeps what the arguments point to in place until the
// call is over.
//
//go:uintptrescapes
func (o *object) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.table[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return hresult(uint32(r))
	}
	return nil
}

func (o *object) release() {
	if o != nil {
		o.call(2)
	}
}

type hresult uint32

func (h hresult) Error() string { return fmt.Sprintf("Windows audio error %08X", uint32(h)) }

type waveFormat struct {
	tag, channels  uint16
	rate, perSec   uint32
	align, bits, _ uint16
}

func defaultDevice(enum *object) (dev *object, id string, err error) {
	if err = enum.call(4, 0, 0, uintptr(unsafe.Pointer(&dev))); err != nil { // GetDefaultAudioEndpoint(render, console)
		if err == hresult(notFound) {
			err = ErrNoDevice
		}
		return nil, "", err
	}
	var p *uint16
	if dev.call(5, uintptr(unsafe.Pointer(&p))) == nil { // GetId
		id = windows.UTF16PtrToString(p)
		windows.CoTaskMemFree(unsafe.Pointer(p))
	}
	return dev, id, nil
}

// Capture hands over what this machine plays, PacketFrames at a time, until
// ctx ends. It follows the user to another device. Nothing comes while the
// machine is silent. The microphone is never opened.
func Capture(ctx context.Context, out func([]int16)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err == nil || errors.Is(err, syscall.Errno(1)) {
		defer windows.CoUninitialize()
	}
	var enum *object
	if r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidEnumerator)), 0, 23,
		uintptr(unsafe.Pointer(&iidEnumerator)), uintptr(unsafe.Pointer(&enum))); int32(r) < 0 {
		return hresult(uint32(r))
	}
	defer enum.release()
	worked := false
	for ctx.Err() == nil {
		opened, err := listen(ctx, enum, out)
		worked = worked || opened
		if err != nil && !worked {
			return err // it never started, so tell the user
		}
		// A device was unplugged or another chosen: take the current one.
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	return nil
}

func listen(ctx context.Context, enum *object, out func([]int16)) (opened bool, err error) {
	dev, id, err := defaultDevice(enum)
	if err != nil {
		return false, err
	}
	defer dev.release()
	var client, capture *object
	if err = dev.call(3, uintptr(unsafe.Pointer(&iidClient)), 23, 0, uintptr(unsafe.Pointer(&client))); err != nil { // Activate
		return false, err
	}
	defer client.release()
	f := waveFormat{tag: 1, channels: Channels, rate: Rate, perSec: Rate * Channels * 2, align: Channels * 2, bits: 16}
	if err = client.call(3, 0, streamFlags, bufferLength, 0, uintptr(unsafe.Pointer(&f)), 0); err != nil { // Initialize
		return false, err
	}
	if err = client.call(14, uintptr(unsafe.Pointer(&iidCapture)), uintptr(unsafe.Pointer(&capture))); err != nil { // GetService
		return false, err
	}
	defer capture.release()
	if err = client.call(10); err != nil { // Start
		return false, err
	}
	defer client.call(11) // Stop

	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	check := time.Now()
	var pend []int16
	for {
		select {
		case <-ctx.Done():
			return true, nil
		case <-tick.C:
		}
		for {
			var data *int16
			var frames, flags uint32
			if err = capture.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), // GetBuffer
				uintptr(unsafe.Pointer(&flags)), 0, 0); err != nil {
				return true, err
			}
			if frames == 0 {
				break
			}
			n := int(frames) * Channels
			if flags&flagSilent != 0 {
				pend = append(pend, make([]int16, n)...)
			} else {
				pend = append(pend, unsafe.Slice(data, n)...)
			}
			if err = capture.call(4, uintptr(frames)); err != nil { // ReleaseBuffer
				return true, err
			}
			for len(pend) >= PacketFrames*Channels {
				out(pend[:PacketFrames*Channels])
				pend = append(pend[:0], pend[PacketFrames*Channels:]...)
			}
		}
		if time.Since(check) > deviceRecheck {
			check = time.Now()
			d, now, err := defaultDevice(enum)
			if err != nil {
				return true, err
			}
			d.release()
			if now != id {
				return true, nil
			}
		}
	}
}
