package session

import (
	"sync"
	"time"
)

const (
	lockAfter    = 5
	lockBase     = 5 * time.Minute
	lockMax      = 60 * time.Minute
	lockForget   = 24 * time.Hour
	attemptsPerM = 30 // across all sources
	attemptsPerH = 120
)

// Lockout slows down password guessing.
type Lockout struct {
	mu     sync.Mutex
	now    func() time.Time
	src    map[string]*guesser
	recent []time.Time // attempts of the last hour
}

type guesser struct {
	fails int
	locks int
	until time.Time
	last  time.Time
}

// NewLockout uses now as its clock.
func NewLockout(now func() time.Time) *Lockout {
	return &Lockout{now: now, src: map[string]*guesser{}}
}

// Begin asks to try a password. An allowed attempt counts as wrong until
// Success is called, so walking away halfway is not a free guess.
func (l *Lockout) Begin(src string) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	for k, g := range l.src {
		if t.Sub(g.last) > lockForget {
			delete(l.src, k)
		}
	}
	g := l.src[src]
	if g != nil && t.Before(g.until) {
		return false, g.until.Sub(t)
	}
	for len(l.recent) > 0 && t.Sub(l.recent[0]) >= time.Hour {
		l.recent = l.recent[1:]
	}
	if n := len(l.recent); n >= attemptsPerH {
		return false, time.Hour - t.Sub(l.recent[0])
	} else if n >= attemptsPerM {
		if d := t.Sub(l.recent[n-attemptsPerM]); d < time.Minute {
			return false, time.Minute - d
		}
	}
	l.recent = append(l.recent, t)
	if g == nil {
		g = &guesser{}
		l.src[src] = g
	}
	g.last = t
	if g.fails++; g.fails >= lockAfter {
		d := min(lockBase<<min(g.locks, 10), lockMax)
		g.fails, g.locks, g.until = 0, g.locks+1, t.Add(d)
	}
	return true, 0
}

// Success clears a source's record, and its last attempt no longer counts
// against everyone.
func (l *Lockout) Success(src string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.recent); n > 0 {
		l.recent = l.recent[:n-1]
	}
	delete(l.src, src)
}
