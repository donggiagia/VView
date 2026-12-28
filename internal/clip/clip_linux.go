package clip

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"

	"vview/internal/x11"
)

// piece is how much goes into one request. X servers take at least 256 KB.
const piece = 128 << 10

// system is the CLIPBOARD selection of X11. There the text stays with the
// program it was copied in, which hands it out on request, so this one has a
// window of its own and answers for as long as it runs.
type system struct {
	start sync.Once
	err   error
	c     *x11.Conn
	win   xproto.Window
	seq   atomic.Uint32

	mu   sync.Mutex
	text string // while we own the clipboard
	owns bool
	outs map[out][]byte // long texts on their way

	get  sync.Mutex // one at a time
	got  chan xproto.SelectionNotifyEvent
	more chan struct{}
}

type out struct {
	win  xproto.Window
	prop xproto.Atom
}

var theSystem = &system{outs: map[out][]byte{}, got: make(chan xproto.SelectionNotifyEvent, 4), more: make(chan struct{}, 64)}

// System is the X11 clipboard.
func System() Board { return theSystem }

func (s *system) open() error {
	s.start.Do(func() {
		c, err := x11.Open()
		if err != nil {
			s.err = err
			return
		}
		if s.err = xfixes.Init(c.Conn); s.err != nil {
			return
		}
		if _, s.err = xfixes.QueryVersion(c.Conn, 5, 0).Reply(); s.err != nil {
			return
		}
		s.c = c
		if s.win, s.err = xproto.NewWindowId(c.Conn); s.err != nil {
			return
		}
		if s.err = xproto.CreateWindowChecked(c.Conn, 0, s.win, c.Screen.Root, -10, -10, 1, 1, 0, xproto.WindowClassInputOnly,
			0, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange}).Check(); s.err != nil {
			return
		}
		xfixes.SelectSelectionInput(c.Conn, s.win, c.Atom("CLIPBOARD"), xfixes.SelectionEventMaskSetSelectionOwner|
			xfixes.SelectionEventMaskSelectionWindowDestroy|xfixes.SelectionEventMaskSelectionClientClose)
		go s.listen()
	})
	return s.err
}

func (s *system) listen() {
	for {
		ev, err := s.c.WaitForEvent()
		if ev == nil && err == nil {
			return // the X server is gone
		}
		switch e := ev.(type) {
		case xfixes.SelectionNotifyEvent:
			s.seq.Add(1)
		case xproto.SelectionClearEvent:
			s.mu.Lock()
			s.owns, s.text = false, ""
			s.mu.Unlock()
		case xproto.SelectionRequestEvent:
			s.answer(e)
		case xproto.SelectionNotifyEvent:
			select {
			case s.got <- e:
			default:
			}
		case xproto.PropertyNotifyEvent:
			if e.Window == s.win && e.State == xproto.PropertyNewValue {
				select {
				case s.more <- struct{}{}:
				default:
				}
			} else if e.State == xproto.PropertyDelete {
				s.goOn(out{e.Window, e.Atom})
			}
		}
	}
}

func (s *system) Seq() uint32 {
	if s.open() != nil {
		return 0
	}
	return s.seq.Load()
}

func (s *system) Set(text string) error {
	if err := s.open(); err != nil {
		return err
	}
	s.mu.Lock()
	s.text, s.owns = text, true
	s.mu.Unlock()
	clip := s.c.Atom("CLIPBOARD")
	xproto.SetSelectionOwner(s.c.Conn, s.win, clip, xproto.TimeCurrentTime)
	r, err := xproto.GetSelectionOwner(s.c.Conn, clip).Reply()
	if err != nil {
		return err
	}
	if r.Owner != s.win {
		return errors.New("another program keeps the clipboard")
	}
	return nil
}

// answer gives our text to a program that is pasting.
func (s *system) answer(e xproto.SelectionRequestEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prop := e.Property
	if prop == 0 {
		prop = e.Target // very old programs
	}
	a := s.c.Atom
	utf8, incr := a("UTF8_STRING"), a("INCR")
	put := func(typ xproto.Atom, format byte, n int, b []byte) bool {
		return xproto.ChangePropertyChecked(s.c.Conn, xproto.PropModeReplace, e.Requestor, prop, typ, format, uint32(n), b).Check() == nil
	}
	ok := false
	switch {
	case !s.owns:
	case e.Target == a("TARGETS"):
		all := []xproto.Atom{a("TARGETS"), utf8, a("text/plain;charset=utf-8"), a("text/plain"), a("TEXT"), xproto.AtomString}
		b := make([]byte, 4*len(all))
		for i, t := range all {
			xgb.Put32(b[4*i:], uint32(t))
		}
		ok = put(xproto.AtomAtom, 32, len(all), b)
	case e.Target == utf8, e.Target == a("text/plain;charset=utf-8"), e.Target == a("text/plain"), e.Target == a("TEXT"), e.Target == xproto.AtomString:
		typ := e.Target
		if typ == a("TEXT") {
			typ = utf8
		}
		if b := []byte(s.text); len(b) <= piece {
			ok = put(typ, 8, len(b), b)
		} else {
			// Too long for one go: the other program deletes each piece to
			// ask for the next.
			xproto.ChangeWindowAttributes(s.c.Conn, e.Requestor, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange})
			size := make([]byte, 4)
			xgb.Put32(size, uint32(len(b)))
			if ok = put(incr, 32, 1, size); ok {
				if len(s.outs) > 16 {
					clear(s.outs) // left behind by programs that gave up
				}
				s.outs[out{e.Requestor, prop}] = b
			}
		}
	}
	n := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target}
	if ok {
		n.Property = prop
	}
	xproto.SendEvent(s.c.Conn, false, e.Requestor, 0, string(n.Bytes()))
}

func (s *system) goOn(o out) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.outs[o]
	if !ok {
		return
	}
	n := min(len(b), piece)
	xproto.ChangeProperty(s.c.Conn, xproto.PropModeReplace, o.win, o.prop, s.c.Atom("UTF8_STRING"), 8, uint32(n), b[:n])
	if n == 0 { // an empty piece says that this was all
		delete(s.outs, o)
	} else {
		s.outs[o] = b[n:]
	}
}

func (s *system) Get() (string, error) {
	if err := s.open(); err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.owns {
		defer s.mu.Unlock()
		return s.text, nil
	}
	s.mu.Unlock()
	s.get.Lock()
	defer s.get.Unlock()
	for len(s.got) > 0 {
		<-s.got
	}
	for len(s.more) > 0 {
		<-s.more
	}
	utf8, prop := s.c.Atom("UTF8_STRING"), s.c.Atom("VVIEW_CLIP")
	xproto.ConvertSelection(s.c.Conn, s.win, s.c.Atom("CLIPBOARD"), utf8, prop, xproto.TimeCurrentTime)
	limit := time.After(2 * time.Second)
	select {
	case e := <-s.got:
		if e.Property == 0 {
			return "", nil // no text, a picture perhaps
		}
	case <-limit:
		return "", nil // its owner hangs; no reason to ask forever
	}
	b, typ, err := s.take(prop)
	if err != nil || typ != s.c.Atom("INCR") {
		return clean(b), err
	}
	var all []byte
	for {
		select {
		case <-s.more:
		case <-limit:
			return "", nil
		}
		b, typ, err := s.take(prop)
		if err != nil {
			return "", err
		}
		if typ == 0 {
			continue // news of a piece already taken
		}
		if len(b) == 0 {
			return clean(all), nil
		}
		if all = append(all, b...); len(all) > MaxText {
			return "", nil
		}
	}
}

// take reads a property and deletes it.
func (s *system) take(prop xproto.Atom) ([]byte, xproto.Atom, error) {
	r, err := xproto.GetProperty(s.c.Conn, true, s.win, prop, xproto.GetPropertyTypeAny, 0, (MaxText+4)/4).Reply()
	if err != nil {
		return nil, 0, err
	}
	if r.BytesAfter > 0 { // more than is shared, and so not deleted either
		xproto.DeleteProperty(s.c.Conn, s.win, prop)
		return nil, r.Type, nil
	}
	return r.Value, r.Type, nil
}

func clean(b []byte) string {
	return strings.TrimRight(strings.ToValidUTF8(string(b), "\uFFFD"), "\x00")
}
