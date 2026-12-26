package autostart

import "testing"

func TestSetAndClear(t *testing.T) {
	e := Entry{"VView-selftest"}
	defer e.Set(false)
	if e.Enabled() {
		t.Fatal("left over from an earlier run")
	}
	if err := e.Set(true); err != nil || !e.Enabled() {
		t.Fatal("not enabled", err)
	}
	for i := 0; i < 2; i++ {
		if err := e.Set(false); err != nil || e.Enabled() {
			t.Fatal("not disabled", err)
		}
	}
}
