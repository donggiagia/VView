package input

import (
	"errors"
	"sync"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	"vview/internal/screen"
	"vview/internal/x11"
)

type system struct {
	mu   sync.Mutex
	c    *x11.Conn
	down map[uint8]bool
	dx   int // what is left of wheel movements smaller than a notch
	dy   int
	text typist
}

// System sends events to the X server through its XTEST extension.
func System() Sink { return &system{down: map[uint8]bool{}} }

func (s *system) open() error {
	if s.c != nil {
		return nil
	}
	c, err := x11.Open()
	if err != nil {
		return err
	}
	if err := xtest.Init(c.Conn); err != nil {
		c.Close()
		return errors.New("the X server has no XTEST extension")
	}
	s.c = c
	return nil
}

func (s *system) fake(kind, detail byte, x, y int) {
	xtest.FakeInput(s.c.Conn, kind, detail, 0, s.c.Screen.Root, int16(x), int16(y), 0)
}

func (s *system) moveTo(x, y float64, m screen.Monitor) {
	s.fake(xproto.MotionNotify, 0, m.X+int(x*float64(m.W-1)+0.5), m.Y+int(y*float64(m.H-1)+0.5))
}

func (s *system) click(button byte, times int) {
	for range times {
		s.fake(xproto.ButtonPress, button, 0, 0)
		s.fake(xproto.ButtonRelease, button, 0, 0)
	}
}

func (s *system) Apply(e Event, m screen.Monitor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.open(); err != nil {
		return err
	}
	switch e.T {
	case Move:
		s.moveTo(e.X, e.Y, m)
	case Button:
		if e.X >= 0 {
			s.moveTo(e.X, e.Y, m)
		}
		kind := byte(xproto.ButtonRelease)
		if e.Down {
			kind = xproto.ButtonPress
		}
		s.fake(kind, [5]byte{1, 2, 3, 8, 9}[e.B], 0, 0)
	case Wheel:
		up, down := notches(&s.dy, e.DY)
		s.click(4, up)
		s.click(5, down)
		left, right := notches(&s.dx, e.DX)
		s.click(6, left)
		s.click(7, right)
	case Key:
		k := xKeycode(e.Code)
		// The X server repeats a held key by itself, so the repetitions
		// that come from the other machine would double them.
		if k == 0 || s.down[k] == e.Down {
			return nil
		}
		kind := byte(xproto.KeyRelease)
		if e.Down {
			kind = xproto.KeyPress
			s.down[k] = true
		} else {
			delete(s.down, k)
		}
		s.fake(kind, k, 0, 0)
	case Text:
		return s.text.write(s, e.S)
	}
	return nil
}

// typist enters characters that no key has. It gives them to keys the
// keyboard does not use, and remembers which, since programs need a moment
// to notice.
type typist struct {
	spare []xproto.Keycode
	has   map[uint32]int // place in spare of a character
	held  []uint32       // character of a place in spare
	next  int
	per   int
}

const (
	noticeTime = 30 * time.Millisecond
	mostSpare  = 24
)

func (t *typist) prepare(c *x11.Conn) error {
	if t.spare != nil {
		return nil
	}
	lo, hi := c.Setup.MinKeycode, c.Setup.MaxKeycode
	r, err := xproto.GetKeyboardMapping(c.Conn, lo, byte(hi-lo+1)).Reply()
	if err != nil {
		return err
	}
	t.per = int(r.KeysymsPerKeycode)
	known := map[uint8]bool{}
	for c := range scancodes {
		known[xKeycode(c)] = true
	}
	for i := int(hi - lo); i >= 0 && len(t.spare) < mostSpare; i-- { // the high ones are the least used
		free := !known[uint8(int(lo)+i)]
		for _, k := range r.Keysyms[i*t.per : (i+1)*t.per] {
			free = free && k == 0
		}
		if free {
			t.spare = append(t.spare, xproto.Keycode(int(lo)+i))
		}
	}
	if len(t.spare) == 0 {
		return errors.New("the keyboard has no unused keys to type other characters with")
	}
	t.has, t.held = map[uint32]int{}, make([]uint32, len(t.spare))
	return nil
}

func (t *typist) write(s *system, text string) error {
	if err := t.prepare(s.c); err != nil {
		return err
	}
	var syms []uint32
	for _, r := range text {
		if k := keysym(r); k != 0 {
			syms = append(syms, k)
		}
	}
	for len(syms) > 0 {
		// As many as there are keys for, so that none changes its meaning
		// before the programs have seen it pressed.
		n, taken := 0, map[int]bool{}
		changed := false
		for ; n < len(syms); n++ {
			if i, ok := t.has[syms[n]]; ok {
				taken[i] = true
				continue
			}
			if len(taken) == len(t.spare) {
				break
			}
			for taken[t.next] {
				t.next = (t.next + 1) % len(t.spare)
			}
			i := t.next
			t.next = (t.next + 1) % len(t.spare)
			delete(t.has, t.held[i])
			t.held[i], t.has[syms[n]], taken[i] = syms[n], i, true
			// The same on both levels: Shift may be down.
			xproto.ChangeKeyboardMapping(s.c.Conn, 1, t.spare[i], 2, []xproto.Keysym{xproto.Keysym(syms[n]), xproto.Keysym(syms[n])})
			changed = true
		}
		if changed {
			if err := s.c.Sync(); err != nil {
				return err
			}
			time.Sleep(noticeTime)
		}
		for _, k := range syms[:n] {
			c := byte(t.spare[t.has[k]])
			s.fake(xproto.KeyPress, c, 0, 0)
			s.fake(xproto.KeyRelease, c, 0, 0)
		}
		if syms = syms[n:]; len(syms) > 0 {
			s.c.Sync()
			time.Sleep(noticeTime)
		}
	}
	return nil
}
