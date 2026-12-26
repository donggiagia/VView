package input

import (
	"math"
	"testing"
	"unsafe"

	"vview/internal/screen"
)

type rec struct{ ev []Event }

func (r *rec) Apply(e Event, _ screen.Monitor) error { r.ev = append(r.ev, e); return nil }

func TestReleaseAllOnDisconnect(t *testing.T) {
	r := &rec{}
	tr := NewTracker(r)
	m := screen.Monitor{W: 100, H: 100}
	for _, e := range []Event{
		{T: Key, Code: "ControlLeft", Down: true}, {T: Key, Code: "KeyA", Down: true}, {T: Key, Code: "KeyA"},
		{T: Button, B: 0, Down: true}, {T: Button, B: 2, Down: true}, {T: Button, B: 2},
	} {
		tr.Apply(e, m)
	}
	r.ev = nil
	tr.ReleaseAll()
	if len(r.ev) != 2 || r.ev[0].Code != "ControlLeft" || r.ev[0].Down || r.ev[1].T != Button || r.ev[1].B != 0 || r.ev[1].Down {
		t.Fatalf("%+v", r.ev)
	}
	r.ev = nil
	tr.ReleaseAll()
	if len(r.ev) != 0 {
		t.Fatal("released twice")
	}
}

func TestIgnoresNonsenseAndClamps(t *testing.T) {
	r := &rec{}
	tr := NewTracker(r)
	m := screen.Monitor{W: 100, H: 100}
	for _, e := range []Event{{T: Key, Code: "Nope", Down: true}, {T: Key, Code: "KeyA"}, {T: Button, B: 9, Down: true}, {T: "?"},
		{T: Text}, {T: Text, S: "\xff"}, {T: Text, S: string(make([]byte, 65))}} {
		tr.Apply(e, m)
	}
	if len(r.ev) != 0 {
		t.Fatalf("%+v", r.ev)
	}
	tr.Apply(Event{T: Move, X: -3, Y: math.NaN()}, m)
	tr.Apply(Event{T: Move, X: 7, Y: math.Inf(1)}, m)
	if r.ev[0].X != 0 || r.ev[0].Y != 0 || r.ev[1].X != 1 || r.ev[1].Y != 1 {
		t.Fatalf("%+v", r.ev)
	}
}

func TestKeymapCoversKeyboard(t *testing.T) {
	seen := map[uint16]string{}
	for c, s := range scancodes {
		if o, ok := seen[s]; ok {
			t.Errorf("%s and %s share scancode %#x", c, o, s)
		}
		seen[s] = c
	}
	for c := 'A'; c <= 'Z'; c++ {
		if _, ok := scancodes["Key"+string(c)]; !ok {
			t.Errorf("Key%c missing", c)
		}
	}
}

func TestStructSizes(t *testing.T) {
	if unsafe.Sizeof(mouseInput{}) != 40 || unsafe.Sizeof(keyInput{}) != 40 {
		t.Fatal(unsafe.Sizeof(mouseInput{}), unsafe.Sizeof(keyInput{}))
	}
}

// TestSendInputHarmless presses F24, which nothing uses, and re-places the
// pointer where it already is.
func TestSendInputHarmless(t *testing.T) {
	ms := func() []screen.Monitor {
		s, err := screen.NewGDI()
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
