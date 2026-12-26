package supervise

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	var b Backoff
	for i, want := range []int{3, 3, 3, 3, 3, 6, 12, 24, 48, 60, 60, 60} {
		if got := b.Next(time.Second); got != time.Duration(want)*time.Second {
			t.Fatalf("crash %d: %v, want %ds", i+1, got, want)
		}
	}
	if got := b.Next(time.Minute); got != 3*time.Second {
		t.Fatalf("after a stable minute: %v", got)
	}
}

type code int

func (c code) Wait() int { return int(c) }

func simulate(codes []int, enabled bool, failStart int) (starts int, delays int) {
	clock := time.Unix(0, 0)
	run(context.Background(), nil, func() (Proc, error) {
		starts++
		if starts <= failStart {
			return nil, errors.New("no")
		}
		return code(codes[starts-1]), nil
	}, func() bool { return enabled }, func(d time.Duration) <-chan time.Time {
		delays++
		c := make(chan time.Time, 1)
		c <- clock
		return c
	}, func() time.Time { return clock })
	return
}

func TestRestartRules(t *testing.T) {
	if s, d := simulate([]int{0}, true, 0); s != 1 || d != 0 {
		t.Errorf("clean exit: %d starts, %d delays", s, d)
	}
	if s, d := simulate([]int{2, 1, 0}, true, 0); s != 3 || d != 2 {
		t.Errorf("crashes: %d starts, %d delays", s, d)
	}
	if s, _ := simulate([]int{2, 0}, false, 0); s != 1 {
		t.Errorf("restart switched off: %d starts", s)
	}
	if s, _ := simulate([]int{0, 0, 0}, true, 2); s != 3 {
		t.Errorf("failed starts: %d starts", s)
	}
}

func TestAdoptedProcess(t *testing.T) {
	starts := 0
	run(context.Background(), code(1), func() (Proc, error) { starts++; return code(0), nil },
		func() bool { return true }, func(time.Duration) <-chan time.Time { return time.After(0) }, time.Now)
	if starts != 1 {
		t.Fatal(starts)
	}
}
