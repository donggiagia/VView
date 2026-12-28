package core

import (
	"log"
	"os"
	"path/filepath"
	"sync"

	"vview/internal/desktop"
)

// wall takes the background picture off this desktop while someone controls
// it, which spares the line a photograph. A file remembers that it is off, so
// that it comes back even after a crash.
type wall struct {
	marker string
	status func() (bool, error)
	show   func(bool) error

	mu   sync.Mutex // held while changing it
	want struct {
		sync.Mutex
		away bool
	}
}

// RestoreWallpaper brings the background picture back if VView was stopped
// while it was off.
func RestoreWallpaper(dir string) { newWall(dir).restore() }

func newWall(dir string) *wall {
	w := &wall{marker: filepath.Join(dir, "wallpaper.off"), status: desktop.Wallpaper}
	w.show = func(on bool) error { return desktop.ShowWallpaper(on, filepath.Join(dir, "wallpaper.was")) }
	if os.Getenv("VVIEW_DATA_DIR") != "" { // a trial copy leaves the real desktop alone
		w.status = func() (bool, error) { return false, nil }
	}
	return w
}

// away hides the picture or brings it back, soon.
func (w *wall) away(on bool) {
	w.want.Lock()
	w.want.away = on
	w.want.Unlock()
	go w.settle()
}

// settle does what was asked for last.
func (w *wall) settle() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.want.Lock()
	away := w.want.away
	w.want.Unlock()
	_, err := os.Stat(w.marker)
	gone := err == nil
	switch {
	case away && !gone:
		if on, err := w.status(); err != nil || !on {
			return // there is none, or its owner has switched it off
		}
		if err := os.WriteFile(w.marker, nil, 0o600); err != nil {
			return // could not be undone after a crash
		}
		if err := w.show(false); err != nil {
			log.Print(err)
			os.Remove(w.marker)
		}
	case !away && gone:
		if err := w.show(true); err != nil {
			log.Print(err) // the file stays, for the next start
			return
		}
		os.Remove(w.marker)
	}
}

// restore brings the picture back before returning.
func (w *wall) restore() {
	w.want.Lock()
	w.want.away = false
	w.want.Unlock()
	w.settle()
}
