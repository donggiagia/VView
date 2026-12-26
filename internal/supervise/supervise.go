// Package supervise keeps a child process running.
package supervise

import (
	"context"
	"log"
	"time"
)

// ExitClean is the exit code of a process that was told to quit.
const ExitClean = 0

const (
	baseDelay = 3 * time.Second
	maxDelay  = 60 * time.Second
	quickRuns = 5
	stable    = time.Minute
)

// Backoff decides how long to wait before a restart.
type Backoff struct{ crashes int }

// Next returns the wait after a process that ran for ran has crashed.
func (b *Backoff) Next(ran time.Duration) time.Duration {
	if ran >= stable {
		b.crashes = 0
	}
	b.crashes++
	if b.crashes <= quickRuns {
		return baseDelay
	}
	return min(baseDelay<<min(b.crashes-quickRuns, 10), maxDelay)
}

// Proc is a running process.
type Proc interface {
	// Wait returns the exit code.
	Wait() int
}

// Run starts a process and restarts it after every crash, until it exits
// cleanly, enabled reports false, or ctx ends. first, if not nil, is an
// already running process to look after.
func Run(ctx context.Context, first Proc, start func() (Proc, error), enabled func() bool) {
	run(ctx, first, start, enabled, func(d time.Duration) <-chan time.Time { return time.After(d) }, time.Now)
}

func run(ctx context.Context, p Proc, start func() (Proc, error), enabled func() bool,
	after func(time.Duration) <-chan time.Time, now func() time.Time) {
	var b Backoff
	for {
		begun := now()
		if p == nil {
			var err error
			if p, err = start(); err != nil {
				log.Printf("start failed: %v", err)
			}
		}
		if p != nil {
			code := p.Wait()
			p = nil
			if code == ExitClean {
				return
			}
			log.Printf("process stopped unexpectedly, code %d", code)
		}
		if !enabled() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-after(b.Next(now().Sub(begun))):
		}
	}
}
