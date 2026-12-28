// Package input replays the viewer's mouse and keyboard on this machine.
package input

import (
	"errors"
	"math"
	"sync"
	"unicode/utf8"

	"vview/internal/screen"
)

// ErrRefused means the system blocked the input. On Windows that is usually
// because a program running as administrator is in front.
var ErrRefused = errors.New("input refused by the system")

// Event kinds.
const (
	Move   = "m"
	Button = "b"
	Wheel  = "w"
	Key    = "k"
	Text   = "t" // characters composed on the viewer, e.g. by Unikey
)

// Event is one action. X and Y run from 0 to 1 across the viewed monitor.
type Event struct {
	T    string  `json:"t"`
	X    float64 `json:"x,omitempty"`
	Y    float64 `json:"y,omitempty"`
	B    int     `json:"b,omitempty"` // 0 left, 1 middle, 2 right, 3 back, 4 forward
	DX   int     `json:"dx,omitempty"`
	DY   int     `json:"dy,omitempty"`
	Code string  `json:"c,omitempty"` // KeyboardEvent.code
	Down bool    `json:"d,omitempty"`
	S    string  `json:"s,omitempty"` // for Text
}

// Sink performs events.
type Sink interface {
	Apply(Event, screen.Monitor) error
}

// Tracker remembers what is held down so it can be let go when a session
// ends, however it ends.
type Tracker struct {
	mu   sync.Mutex
	sink Sink
	mon  screen.Monitor
	keys map[string]bool
	btns map[int]bool
}

// NewTracker wraps a sink.
func NewTracker(s Sink) *Tracker {
	return &Tracker{sink: s, keys: map[string]bool{}, btns: map[int]bool{}}
}

func unit(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}

// Apply checks, records and performs an event. Unknown keys and buttons are
// ignored.
func (t *Tracker) Apply(e Event, m screen.Monitor) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.mon = m
	e.X, e.Y = unit(e.X), unit(e.Y)
	switch e.T {
	case Move:
	case Wheel:
		e.DX, e.DY = min(max(e.DX, -2400), 2400), min(max(e.DY, -2400), 2400)
	case Button:
		if e.B < 0 || e.B > 4 || (!e.Down && !t.btns[e.B]) {
			return nil
		}
		if e.Down {
			t.btns[e.B] = true
		} else {
			delete(t.btns, e.B)
		}
	case Key:
		if _, ok := scancodes[e.Code]; !ok || (!e.Down && !t.keys[e.Code]) {
			return nil
		}
		if e.Down {
			t.keys[e.Code] = true
		} else {
			delete(t.keys, e.Code)
		}
	case Text:
		if e.S == "" || len(e.S) > 64 || !utf8.ValidString(e.S) {
			return nil
		}
	default:
		return nil
	}
	return t.sink.Apply(e, m)
}

// ReleaseAll lets go of every held key and button.
func (t *Tracker) ReleaseAll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for c := range t.keys {
		t.sink.Apply(Event{T: Key, Code: c}, t.mon)
	}
	for b := range t.btns {
		// X < 0 means "where the pointer already is".
		t.sink.Apply(Event{T: Button, B: b, X: -1}, t.mon)
	}
	clear(t.keys)
	clear(t.btns)
}

// notches adds a wheel movement to what is left of earlier ones and takes out
// whole notches, first those against the direction of the page.
func notches(rest *int, d int) (back, on int) {
	const notch = 120
	if (d > 0) != (*rest > 0) {
		*rest = 0 // the direction changed
	}
	*rest += d
	n := *rest / notch
	*rest -= n * notch
	return max(-n, 0), max(n, 0)
}
