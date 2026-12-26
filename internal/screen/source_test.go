package screen

import "testing"

func TestAllMonitorsAtOnce(t *testing.T) {
	one := []Monitor{{W: 1920, H: 1080, Primary: true}}
	if got := withAll(one); len(got) != 1 {
		t.Fatalf("one monitor needs no such choice: %v", got)
	}
	// The second is to the left of the main one, higher and smaller.
	got := withAll([]Monitor{{W: 1920, H: 1080, Primary: true}, {X: -1280, Y: -200, W: 1280, H: 1024}})
	if want := (Monitor{X: -1280, Y: -200, W: 3200, H: 1280, All: true}); len(got) != 3 || got[2] != want {
		t.Fatalf("got %v", got)
	}
}
