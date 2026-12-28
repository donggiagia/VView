package session

import (
	"testing"
	"time"
)

// A line that carries rate bytes a second and is trip long both ways.
func runPace(rate float64, trip, busy time.Duration) (used float64, wait time.Duration) {
	now := time.Unix(0, 0)
	p := newPace(func() time.Time { return now }, trip)
	type due struct {
		seq uint32
		at  time.Time
	}
	var flying []due
	free, sent, seq := now, 0, uint32(0)
	for end := now.Add(busy); now.Before(end); now = now.Add(time.Millisecond) {
		for len(flying) > 0 && !flying[0].at.After(now) {
			p.acked(flying[0].seq)
			flying = flying[1:]
		}
		n := p.room()
		if n == 0 {
			continue
		}
		seq++
		p.sent(seq, n)
		sent += n
		if free.Before(now) {
			free = now
		}
		free = free.Add(time.Duration(float64(n) / rate * float64(time.Second)))
		flying = append(flying, due{seq, free.Add(trip)})
		if now.After(time.Unix(0, 0).Add(busy / 2)) { // once settled
			wait = max(wait, free.Sub(now))
		}
	}
	return float64(sent) / busy.Seconds() / rate, wait
}

func TestPaceFillsTheLineWithoutQueues(t *testing.T) {
	for _, l := range []struct {
		mbit float64
		trip time.Duration
	}{{2, 90 * time.Millisecond}, {8, 50 * time.Millisecond}, {20, 180 * time.Millisecond}, {100, 10 * time.Millisecond}} {
		used, wait := runPace(l.mbit*125000, l.trip, 8*time.Second)
		// 32 KB, the least that is ever under way, take 130 ms at 2 Mbit/s.
		if used < 0.75 || wait > l.trip/4+170*time.Millisecond {
			t.Errorf("%v Mbit/s, %v: %.0f%% used, up to %v in the queue", l.mbit, l.trip, used*100, wait)
		}
	}
}

func TestPaceForgets(t *testing.T) {
	p := newPace(time.Now, 0)
	p.sent(1, 1<<20)
	if p.room() != 0 {
		t.Fatal("room beside a megabyte")
	}
	p.acked(7) // never sent
	p.forget()
	if p.room() == 0 {
		t.Fatal("no room after starting over")
	}
	p.acked(1) // from before
	if p.under != 0 {
		t.Fatal(p.under)
	}
}
