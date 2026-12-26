// Package screen captures the desktop and turns it into small updates.
package screen

import (
	"errors"
	"image"
)

// Monitor is one display in virtual-desktop pixels.
type Monitor struct {
	X, Y, W, H int
	Primary    bool
}

// ErrBlocked means Windows is showing a desktop this process may not see:
// the lock screen, the sign-in screen or a UAC prompt.
var ErrBlocked = errors.New("desktop not accessible")

// Source captures one monitor at a time. It is used from a single goroutine.
type Source interface {
	Monitors() []Monitor
	// Select chooses the monitor; out-of-range falls back to the primary.
	Select(i int)
	// Current is the selected monitor and its index.
	Current() (int, Monitor)
	// Grab returns the current picture. It is valid until the next Grab.
	Grab() (*image.RGBA, error)
	// Cursor is a CSS cursor name for the pointer's present shape.
	Cursor() string
	Close()
}
