package server

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// limiter allows n events per window for each key.
type limiter struct {
	mu   sync.Mutex
	n    int
	win  time.Duration
	keys map[string]*entry
}

type entry struct {
	l    *rate.Limiter
	last time.Time
}

func newLimiter(n int, win time.Duration) *limiter {
	return &limiter{n: n, win: win, keys: map[string]*entry{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.keys[key]
	if e == nil {
		e = &entry{l: rate.NewLimiter(rate.Every(l.win/time.Duration(l.n)), l.n)}
		l.keys[key] = e
	}
	e.last = time.Now()
	return e.l.Allow()
}

func (l *limiter) sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, e := range l.keys {
		if time.Since(e.last) > l.win {
			delete(l.keys, k)
		}
	}
}
