package session

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vview/internal/proto"
	"vview/internal/relay"
)

// Both controls a machine through VView itself and, where the machine has it,
// through its service as well. While the service answers, pictures and input
// go through it, because it reaches the sign-in, lock and UAC screens too.
// Everything else stays with the main session, which also decides when both end.
type Both struct {
	*Viewer
	dial func(context.Context) (*relay.Client, error)
	pw   string
	o    ViewerOptions
	kick chan struct{}

	side   atomic.Pointer[Viewer] // in front while not nil; changed under mu
	mu     sync.Mutex             // held while telling the owner something about the screen
	caps   []string
	secure string // ID of the service
}

// ConnectBoth is Connect, plus the service if there is one.
func ConnectBoth(ctx context.Context, dial func(context.Context) (*relay.Client, error), target, pw string, o ViewerOptions) (*Both, error) {
	b := &Both{dial: dial, pw: pw, o: o, kick: make(chan struct{}, 1)}
	c, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	mo := o
	mo.OnFrame = func(f []byte) { b.fromScreen(false, func() { o.OnFrame(f) }) }
	mo.OnCtl = func(c Ctl) {
		switch c.T {
		case CCaps:
			b.learn(c.S)
		case CMons, CCursor, CBlocked, CRefused:
			b.fromScreen(false, func() { o.OnCtl(c) })
		default:
			o.OnCtl(c)
		}
	}
	if b.Viewer, err = Connect(ctx, c, target, pw, mo); err != nil {
		return nil, err
	}
	go b.keep()
	return b, nil
}

// fromScreen runs f if its side is the one being watched.
func (b *Both) fromScreen(side bool, f func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if side == (b.side.Load() != nil) {
		f()
	}
}

func (b *Both) learn(s string) {
	b.mu.Lock()
	b.caps, b.secure = nil, ""
	for _, c := range strings.Fields(s) {
		if id, ok := strings.CutPrefix(c, CapSecure); ok {
			if id, err := proto.ParseID(id); err == nil {
				b.secure = id
			}
			continue
		}
		b.caps = append(b.caps, c)
	}
	b.tellCaps()
	b.mu.Unlock()
	select {
	case b.kick <- struct{}{}:
	default:
	}
}

// tellCaps says what can be done right now. b.mu is held.
func (b *Both) tellCaps() {
	c := strings.Join(b.caps, " ")
	if b.side.Load() != nil {
		c += " sas"
	}
	b.o.OnCtl(Ctl{T: CCaps, S: c})
}

const (
	sideWait    = 2 * time.Second
	sideWaitMax = 30 * time.Second
)

// keep has the service in front whenever it can be reached.
func (b *Both) keep() {
	wait := sideWait
	for {
		b.mu.Lock()
		id := b.secure
		b.mu.Unlock()
		again := time.After(wait)
		if id == "" {
			again = nil
		} else if began := time.Now(); b.through(id) && time.Since(began) > time.Minute {
			wait = sideWait
		} else {
			wait = min(wait*2, sideWaitMax)
		}
		select {
		case <-b.Done():
			return
		case <-b.kick:
			wait = sideWait
		case <-again:
		}
	}
}

// through runs one session with the service and reports whether it came about.
func (b *Both) through(id string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	go func() {
		select {
		case <-b.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	c, err := b.dial(ctx)
	if err != nil {
		return false
	}
	up := make(chan struct{})
	s, err := Connect(ctx, c, id, b.pw, ViewerOptions{
		OnFrame: func(f []byte) { <-up; b.fromScreen(true, func() { b.o.OnFrame(f) }) },
		OnCtl: func(c Ctl) {
			<-up
			switch c.T {
			case CMons, CCursor, CBlocked, CRefused, CSAS:
				b.fromScreen(true, func() { b.o.OnCtl(c) })
			}
		},
	})
	if err != nil {
		logf("secure screens: %v", err)
		return false
	}
	b.Viewer.Send(Ctl{T: CRelease})
	b.Viewer.Send(Ctl{T: CWatch})
	b.mu.Lock()
	b.side.Store(s)
	b.o.OnCtl(Ctl{T: CBlocked})
	b.tellCaps()
	b.mu.Unlock()
	close(up)
	select {
	case <-s.Done():
	case <-b.Done():
		s.Close()
	}
	b.mu.Lock()
	b.side.Store(nil)
	b.tellCaps()
	b.mu.Unlock()
	b.Viewer.Send(Ctl{T: CWatch, I: 1})
	return true
}

// Send delivers a control message to whichever side it concerns.
func (b *Both) Send(c Ctl) error {
	switch c.T {
	case CInput, CAck, CMonitor, CRelease, CSAS:
		if s := b.side.Load(); s != nil {
			return s.Send(c)
		}
	}
	return b.Viewer.Send(c)
}
