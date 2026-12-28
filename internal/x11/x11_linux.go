// Package x11 opens connections to the X server that shows this desktop.
package x11

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

func init() { xgb.Logger = log.New(io.Discard, "", 0) } // errors reach us as values

// ErrNoDisplay means there is no X server to talk to.
var ErrNoDisplay = errors.New("no X11 display")

// Conn is a connection with what everybody needs to know about it.
type Conn struct {
	*xgb.Conn
	Screen *xproto.ScreenInfo
	Setup  *xproto.SetupInfo

	mu    sync.Mutex
	atoms map[string]xproto.Atom
	names map[xproto.Atom]string
}

// Open connects to the display named in the environment.
func Open() (*Conn, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, ErrNoDisplay
	}
	c, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoDisplay, err)
	}
	s := xproto.Setup(c)
	return &Conn{Conn: c, Setup: s, Screen: s.DefaultScreen(c), atoms: map[string]xproto.Atom{}, names: map[xproto.Atom]string{}}, nil
}

// Atom is the number the server has for a name.
func (c *Conn) Atom(name string) xproto.Atom {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.atoms[name]; ok {
		return a
	}
	r, err := xproto.InternAtom(c.Conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	c.atoms[name] = r.Atom
	return r.Atom
}

// Name undoes Atom.
func (c *Conn) Name(a xproto.Atom) string {
	if a == 0 {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if n, ok := c.names[a]; ok {
		return n
	}
	r, err := xproto.GetAtomName(c.Conn, a).Reply()
	if err != nil {
		return ""
	}
	c.names[a] = r.Name
	return r.Name
}

// Sync returns once the server has done everything asked before.
func (c *Conn) Sync() error {
	_, err := xproto.GetInputFocus(c.Conn).Reply()
	return err
}

// Gone calls f when the X server goes away, which is when the person signs
// out. Nothing else tells a program without windows.
func Gone(f func()) error {
	c, err := Open()
	if err != nil {
		return err
	}
	go func() {
		for {
			if ev, err := c.WaitForEvent(); ev == nil && err == nil {
				f()
				return
			}
		}
	}()
	return nil
}
