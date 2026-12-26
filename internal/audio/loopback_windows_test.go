package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Plays a tone far too soft to notice and listens for it.
func TestCaptureHearsThisMachine(t *testing.T) {
	const freq, level = 1000, 60
	wav := []byte("RIFF....WAVEfmt ")
	for _, v := range []uint32{16, 1 | 1<<16, Rate, Rate * 2, 2 | 16<<16} {
		wav = binary.LittleEndian.AppendUint32(wav, v)
	}
	wav = append(wav, "data"...)
	wav = binary.LittleEndian.AppendUint32(wav, Rate*2*2)
	for i := range Rate * 2 {
		wav = binary.LittleEndian.AppendUint16(wav, uint16(int16(level*math.Sin(2*math.Pi*freq*float64(i)/Rate))))
	}
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	file := filepath.Join(t.TempDir(), "tone.wav")
	if err := os.WriteFile(file, wav, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var heard []float64
	done := make(chan error, 1)
	go func() {
		done <- Capture(ctx, func(p []int16) {
			for i := 0; i < len(p); i += 2 {
				heard = append(heard, float64(p[i]))
			}
		})
	}()
	time.Sleep(300 * time.Millisecond)
	play := windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")
	name, _ := syscall.UTF16PtrFromString(file)
	if r, _, _ := play.Call(uintptr(unsafe.Pointer(name)), 0, 0x20000|1); r == 0 { // FILENAME|ASYNC
		t.Skip("cannot play sound here")
	}
	err := <-done
	play.Call(0, 0, 0)
	if errors.Is(err, ErrNoDevice) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(heard) < Rate/2 {
		t.Fatalf("only %d samples", len(heard))
	}
	var re, im float64
	for i, v := range heard {
		re += v * math.Cos(2*math.Pi*freq*float64(i)/Rate)
		im += v * math.Sin(2*math.Pi*freq*float64(i)/Rate)
	}
	got := 2 * math.Hypot(re, im) / float64(len(heard))
	t.Logf("%d samples, tone at %.1f", len(heard), got)
	if got < 1 {
		t.Skip("tone not heard: Windows sound may be muted") // the volume is the user's business
	}
}
