package session

import "time"

// pace decides how much may be under way to the viewer, from how fast pictures
// have been acknowledged. Whatever is sent beyond that only waits in some queue
// along the line and makes everything after it late.
type pace struct {
	now    func() time.Time
	flight map[uint32]sending
	under  int // bytes under way

	doneAt time.Time // of the last acknowledgement
	busy   []spell
	trips  []sample
	first  time.Duration // what trip was before anything was sent
}

type sending struct {
	n  int
	at time.Time
}

// spell is a time during which the line was carrying n bytes.
type spell struct {
	at   time.Time
	n    int
	took time.Duration
}

type sample struct {
	at time.Time
	d  time.Duration
}

const (
	paceLeast = 32 << 10
	paceMost  = 4 << 20
	paceQueue = 60 * time.Millisecond // of waiting is accepted, to keep the line busy
	paceTells = 6 << 10               // smaller pictures say little about the speed
	rateFor   = 2 * time.Second
	tripFor   = 15 * time.Second
)

func newPace(now func() time.Time, trip time.Duration) *pace {
	return &pace{now: now, flight: map[uint32]sending{}, first: trip}
}

// forget drops what is under way, but not what is known about the line.
func (p *pace) forget() { clear(p.flight); p.under = 0 }

func (p *pace) sent(seq uint32, n int) {
	p.flight[seq] = sending{n, p.now()}
	p.under += n
}

func (p *pace) acked(seq uint32) {
	f, ok := p.flight[seq]
	if !ok {
		return
	}
	delete(p.flight, seq)
	t := p.now()
	p.under -= f.n
	// The line began with it when it got there, or once done with the one before.
	began := f.at.Add(p.trip())
	if p.doneAt.After(began) {
		began = p.doneAt
	}
	p.doneAt = t
	for len(p.trips) > 0 && t.Sub(p.trips[0].at) > tripFor {
		p.trips = p.trips[1:]
	}
	p.trips = append(p.trips, sample{t, t.Sub(f.at)})
	if f.n < paceTells {
		return
	}
	for len(p.busy) > 0 && t.Sub(p.busy[0].at) > rateFor {
		p.busy = p.busy[1:]
	}
	p.busy = append(p.busy, spell{t, f.n, max(t.Sub(began), time.Millisecond)})
}

// rate is what the line has been carrying while busy, in bytes a second.
func (p *pace) rate() float64 {
	n, took := 0, time.Duration(0)
	for _, s := range p.busy {
		n += s.n
		took += s.took
	}
	if n == 0 {
		return 0
	}
	return float64(n) / took.Seconds()
}

// trip is the time to the viewer and back without waiting in queues.
func (p *pace) trip() time.Duration {
	v := p.first
	for i, s := range p.trips {
		if i == 0 && v == 0 || s.d < v {
			v = s.d
		}
	}
	return v
}

// window is how much may be under way.
func (p *pace) window() int {
	w := p.rate() * (1.25*p.trip().Seconds() + paceQueue.Seconds())
	return int(min(max(w, paceLeast), paceMost))
}

// room is how much may be sent now; 0 means wait, rather than send crumbs. It
// is never the whole window, as the line would then be idle until all of that
// was acknowledged.
func (p *pace) room() int {
	w := p.window()
	if r := w - p.under; r >= w/4 {
		return min(r, w/3)
	}
	return 0
}
