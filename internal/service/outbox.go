package service

import (
	"encoding/json"
	"io"
	"sync"
)

// outbox writes messages in order without making the sender wait. One who
// does not read them loses the connection.
type outbox struct {
	w    io.WriteCloser
	c    chan []byte
	once sync.Once
	done chan struct{}
}

func newOutbox(w io.WriteCloser) *outbox {
	o := &outbox{w: w, c: make(chan []byte, 32), done: make(chan struct{})}
	go func() {
		for {
			select {
			case b := <-o.c:
				if _, err := o.w.Write(b); err != nil {
					o.close()
					return
				}
			case <-o.done:
				return
			}
		}
	}()
	return o
}

func (o *outbox) tell(m any) {
	b, _ := json.Marshal(m)
	select {
	case o.c <- append(b, '\n'):
	default:
		o.close()
	}
}

func (o *outbox) close() { o.once.Do(func() { close(o.done); o.w.Close() }) }
