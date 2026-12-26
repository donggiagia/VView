package session

import (
	"fmt"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClock() *clock { return &clock{time.Unix(1_800_000_000, 0)} }

func guess(t *testing.T, l *Lockout, c *clock, src string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if ok, _ := l.Begin(src); !ok {
			t.Fatalf("guess %d refused", i+1)
		}
		c.t = c.t.Add(3 * time.Second)
	}
}

func TestLockGrows(t *testing.T) {
	c := newClock()
	l := NewLockout(c.now)
	for _, m := range []int{5, 10, 20, 40, 60, 60} {
		guess(t, l, c, "a", 5)
		ok, wait := l.Begin("a")
		want := time.Duration(m)*time.Minute - 3*time.Second
		if ok || wait != want {
			t.Fatalf("lock: ok=%v wait=%v want %v", ok, wait, want)
		}
		if ok, _ := l.Begin("b"); !ok {
			t.Fatal("another source must not be locked")
		}
		l.Success("b")
		c.t = c.t.Add(wait)
	}
}

func TestSuccessResets(t *testing.T) {
	c := newClock()
	l := NewLockout(c.now)
	for i := 0; i < 20; i++ {
		guess(t, l, c, "a", 4)
		l.Success("a")
	}
}

func TestHourlyLimit(t *testing.T) {
	c := newClock()
	l := NewLockout(c.now)
	for i := range attemptsPerH { // many machines, each guessing slowly
		if ok, _ := l.Begin(fmt.Sprint(i)); !ok {
			t.Fatal(i)
		}
		c.t = c.t.Add(3 * time.Second)
	}
	if ok, wait := l.Begin("x"); ok || wait != time.Hour-attemptsPerH*3*time.Second {
		t.Fatal(ok, wait)
	}
	c.t = c.t.Add(time.Hour)
	if ok, _ := l.Begin("x"); !ok {
		t.Fatal("still blocked after an hour")
	}
}

func TestGlobalLimit(t *testing.T) {
	c := newClock()
	l := NewLockout(c.now)
	for i := 0; i < 30; i++ {
		if ok, _ := l.Begin(fmt.Sprint(i)); !ok {
			t.Fatal(i)
		}
	}
	if ok, _ := l.Begin("x"); ok {
		t.Fatal("31st guess in a minute allowed")
	}
	c.t = c.t.Add(time.Minute)
	if ok, _ := l.Begin("x"); !ok {
		t.Fatal("still blocked after a minute")
	}
}
