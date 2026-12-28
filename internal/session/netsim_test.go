package session

import (
	"math/rand"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// line imitates one machine's way out to the Internet: so many bits a second,
// a queue in front that drops what does not fit, a delay and random loss.
type line struct {
	transport.Net
	rate  float64 // bytes a second
	delay time.Duration
	queue time.Duration // the longest wait in the queue
	loss  float64

	cut   atomic.Bool // the cable is out
	sent  atomic.Int64
	mu    sync.Mutex
	free  time.Time // when the queue will be empty
	rnd   *rand.Rand
	pipe  chan parcel
	drops atomic.Int64
}

type parcel struct {
	at time.Time
	b  []byte
	to net.Addr
	c  transport.UDPConn
}

type shape struct {
	name        string
	mbit        float64
	delay       time.Duration // one way
	queue       time.Duration
	lossPercent float64
}

var (
	good = shape{"50 Mbit/s", 50, 10 * time.Millisecond, 200 * time.Millisecond, 0}
	home = shape{"8 Mbit/s", 8, 25 * time.Millisecond, 300 * time.Millisecond, 0.5}
	poor = shape{"2 Mbit/s", 2, 45 * time.Millisecond, 400 * time.Millisecond, 2}
)

// onLine puts every new connection on lines of this kind and lists them.
func onLine(t testing.TB, s shape) func() []*line {
	var mu sync.Mutex
	var all []*line
	fakeNet = func() transport.Net {
		n, err := stdnet.NewNet()
		if err != nil {
			t.Error(err)
		}
		l := &line{Net: n, rate: s.mbit * 1e6 / 8, delay: s.delay, queue: s.queue, loss: s.lossPercent / 100,
			rnd: rand.New(rand.NewSource(1)), pipe: make(chan parcel, 1<<16)}
		go l.run()
		mu.Lock()
		all = append(all, l)
		mu.Unlock()
		return l
	}
	t.Cleanup(func() { fakeNet = nil })
	return func() []*line { mu.Lock(); defer mu.Unlock(); return append([]*line(nil), all...) }
}

func (l *line) run() {
	for p := range l.pipe {
		time.Sleep(time.Until(p.at))
		if !l.cut.Load() {
			p.c.WriteTo(p.b, p.to)
		}
	}
}

func (l *line) ListenUDP(network string, a *net.UDPAddr) (transport.UDPConn, error) {
	c, err := l.Net.ListenUDP(network, a)
	if err != nil {
		return nil, err
	}
	return &lineConn{c, l}, nil
}

type lineConn struct {
	transport.UDPConn
	l *line
}

func (c *lineConn) WriteTo(b []byte, to net.Addr) (int, error) {
	l, now := c.l, time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.free.Before(now) {
		l.free = now
	}
	if l.cut.Load() || l.free.Sub(now) > l.queue || l.rnd.Float64() < l.loss {
		l.drops.Add(1)
		return len(b), nil
	}
	l.sent.Add(int64(len(b)))
	l.free = l.free.Add(time.Duration(float64(len(b)+28) / l.rate * 1e9))
	l.pipe <- parcel{l.free.Add(l.delay), append([]byte(nil), b...), to, c.UDPConn}
	return len(b), nil
}
