package desktop

import (
	"runtime"
	"testing"
)

func TestFollower(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // for good: the thread has changed desktop
		var f Follower
		moved, err := f.Sync()
		if err != nil {
			t.Log("nothing to follow here:", err)
			return
		}
		if !moved || f.Name() == "" {
			t.Errorf("first: %v %q", moved, f.Name())
		}
		if moved, err = f.Sync(); moved || err != nil {
			t.Errorf("same desktop again: %v %v", moved, err)
		}
	}()
	<-done
}

// Only looks: a test must not change the desktop of whoever runs it.
func TestWallpaperStatus(t *testing.T) {
	on, err := Wallpaper()
	if err != nil {
		t.Skip(err) // no desktop here
	}
	t.Log("background picture on:", on)
}
