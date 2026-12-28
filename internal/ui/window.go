package ui

// Ways for a window to fill the screen.
const (
	ModeNormal = "normal"
	ModeMax    = "max"
	ModeFull   = "full" // covers the whole monitor, taskbar included
	ModeMin    = "min"  // in the taskbar only, to come back as it was
)

// WindowOptions describes a window. Sizes are in CSS pixels.
type WindowOptions struct {
	Title, URL, DataDir string
	W, H                int
	Fixed               bool // cannot be resized
	ToTray              bool // minimizing closes it; the tray icon remains
	Corner              bool // sits at the lower right, above other windows and not in the taskbar
	Quiet               bool // appears without taking the keyboard
}

// SaveRequest is a file someone offers.
type SaveRequest struct {
	From, Name, Size string
	Dir              string // where to start looking
}

// SaveAnswer is what was decided. Without a Path the file is not wanted.
type SaveAnswer struct {
	Path    string
	Replace bool // the file at Path may be overwritten
	Rest    bool // the same goes for the files that follow
}
