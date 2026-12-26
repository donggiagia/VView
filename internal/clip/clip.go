// Package clip shares clipboard text between two machines.
package clip

import (
	"context"
	"sync/atomic"
	"time"
)

// MaxText is the most text that is shared, in bytes.
const MaxText = 1 << 20

// Board is a clipboard.
type Board interface {
	// Seq changes whenever the clipboard does.
	Seq() uint32
	Get() (string, error)
	Set(string) error
}

// Sync watches a clipboard and applies the other side's changes.
type Sync struct {
	b    Board
	in   chan string
	send func(string)
	hold atomic.Bool
	poke chan struct{}
}

// NewSync calls send with each new local text.
func NewSync(b Board, send func(string)) *Sync {
	return &Sync{b: b, in: make(chan string, 4), send: send, poke: make(chan struct{}, 1)}
}

// Hold stops sending while on. Text from the other side still arrives.
func (s *Sync) Hold(on bool) {
	if s.hold.Swap(on) && !on {
		select {
		case s.poke <- struct{}{}: // about to be pasted, so there is no time to lose
		default:
		}
	}
}

// Remote applies text from the other machine.
func (s *Sync) Remote(text string) {
	if len(text) > MaxText {
		return
	}
	select {
	case s.in <- text:
	default:
	}
}

// Run works until ctx ends. What was on the clipboard before the session
// started is never sent.
func (s *Sync) Run(ctx context.Context) {
	last := s.b.Seq()
	known := ""
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case text := <-s.in:
			if s.b.Set(text) == nil {
				known = text
			}
			last = s.b.Seq()
			continue
		case <-t.C:
		case <-s.poke:
		}
		n := s.b.Seq()
		if n == last || s.hold.Load() {
			continue
		}
		text, err := s.b.Get()
		if err != nil {
			continue // another program holds the clipboard; try again
		}
		last = n
		if text == "" || text == known || len(text) > MaxText {
			continue
		}
		known = text
		s.send(text)
	}
}
