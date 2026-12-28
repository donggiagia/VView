package core

import (
	"errors"
	"testing"
	"time"
)

func TestWallpaperComesBack(t *testing.T) {
	on, changes := true, 0
	var fail error
	dir := t.TempDir()
	start := func() *wall {
		w := newWall(dir)
		w.status = func() (bool, error) { return on, nil }
		w.show = func(v bool) error {
			if fail == nil {
				on = v
				changes++
			}
			return fail
		}
		return w
	}
	hide := func(w *wall) { w.want.away = true; w.settle() }

	w := start()
	hide(w)
	hide(w)
	if on || changes != 1 {
		t.Fatal("not hidden", on, changes)
	}
	w.restore()
	if !on || changes != 2 {
		t.Fatal("not back", on, changes)
	}

	hide(w) // and then VView crashes
	fail = errors.New("explorer is not there yet")
	start().restore()
	if on {
		t.Fatal("cannot be")
	}
	fail = nil
	start().restore()
	if !on {
		t.Fatal("not back after a crash")
	}

	on, changes = false, 0 // the owner has none
	hide(w)
	w.restore()
	if on || changes != 0 {
		t.Fatal("changed what the owner had chosen")
	}

	on = true
	for i := range 21 { // quickly one after the other: the last counts
		w.away(i%2 == 0)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		w.mu.Lock()
		now := on
		w.mu.Unlock()
		if !now {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not hidden at last")
		}
	}
	w.restore()
}
