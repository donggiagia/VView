package input

import (
	"testing"
	"unsafe"

	"vview/internal/screen"
)

func TestStructSizes(t *testing.T) {
	if unsafe.Sizeof(mouseInput{}) != 40 || unsafe.Sizeof(keyInput{}) != 40 {
		t.Fatal(unsafe.Sizeof(mouseInput{}), unsafe.Sizeof(keyInput{}))
	}
}

// TestSendInputHarmless presses F24, which nothing uses, and re-places the
// pointer where it already is.
func TestSendInputHarmless(t *testing.T) {
	ms := func() []screen.Monitor {
		s, err := screen.New()
		if err != nil {
			t.Skip(err)
		}
		defer s.Close()
		return s.Monitors()
	}()
	var before, after struct{ X, Y int32 }
	get := user32.NewProc("GetCursorPos")
	if r, _, _ := get.Call(uintptr(unsafe.Pointer(&before))); r == 0 {
		t.Skip("no desktop")
	}
	var m screen.Monitor
	for _, c := range ms {
		if int(before.X) >= c.X && int(before.X) < c.X+c.W && int(before.Y) >= c.Y && int(before.Y) < c.Y+c.H {
			m = c
		}
	}
	if m.W == 0 {
		t.Skip("pointer is off screen")
	}
	s := System()
	err := s.Apply(Event{T: Move, X: float64(int(before.X)-m.X) / float64(m.W-1), Y: float64(int(before.Y)-m.Y) / float64(m.H-1)}, m)
	if err == ErrRefused {
		t.Skip(err)
	}
	get.Call(uintptr(unsafe.Pointer(&after)))
	if d := max(before.X-after.X, after.X-before.X) + max(before.Y-after.Y, after.Y-before.Y); d > 1 {
		t.Errorf("pointer went from %v to %v (or was moved by hand)", before, after)
	}
	for _, down := range []bool{true, false} {
		if err := s.Apply(Event{T: Key, Code: "F24", Down: down}, m); err != nil {
			t.Fatal(err)
		}
	}
}
