package input

import (
	"runtime"
	"sync"

	"vview/internal/desktop"
	"vview/internal/screen"
)

type following struct {
	once sync.Once
	ask  chan func(*desktop.Follower) // runs on the one thread that follows
}

// Following is System for a service: its events go to whatever desktop is on
// screen, the lock screen and UAC included.
func Following() Sink { return &following{ask: make(chan func(*desktop.Follower))} }

func (f *following) Apply(e Event, m screen.Monitor) error {
	f.once.Do(func() {
		go func() {
			runtime.LockOSThread()
			var d desktop.Follower
			for do := range f.ask {
				do(&d)
			}
		}()
	})
	err := make(chan error, 1)
	f.ask <- func(d *desktop.Follower) {
		if _, e := d.Sync(); e != nil {
			err <- ErrRefused
			return
		}
		err <- system{}.Apply(e, m)
	}
	return <-err
}
