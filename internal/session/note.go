package session

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

// What goes into the log. It has to explain a slow or broken connection to
// someone who only has the logs of both machines, and it never holds
// addresses, names of files or anything people type.

func logf(f string, a ...any) { log.Printf(f, a...) }

func ms(d time.Duration) string { return fmt.Sprintf("%dms", d.Milliseconds()) }

// steps times the stages of making a connection.
type steps struct {
	last time.Time
	done []string
	now  string // the stage under way
}

func (s *steps) next(name string) {
	t := time.Now()
	if s.now != "" {
		s.done = append(s.done, s.now+" "+ms(t.Sub(s.last)))
	}
	s.last, s.now = t, name
}

// String is like "server 80ms, password 210ms, then stopped at way after 15000ms".
func (s *steps) String() string {
	out := strings.Join(s.done, ", ")
	if s.now != "" {
		if out != "" {
			out += ", then "
		}
		out += "stopped at " + s.now + " after " + ms(time.Since(s.last))
	}
	return out
}

// kinds counts the addresses in a description, such as
// "2 host, 1 srflx, 1 relay".
func kinds(sdp string) string {
	n, v6 := map[string]int{}, 0
	for l := range strings.Lines(sdp) {
		if c, ok := parseCandidate(l); ok {
			n[c.typ]++
			if c.ip != nil && c.ip.To4() == nil {
				v6++
			}
		}
	}
	var out []string
	for _, k := range []string{"host", "srflx", "prflx", "relay"} {
		if n[k] > 0 {
			out = append(out, fmt.Sprintf("%d %s", n[k], k))
		}
	}
	if len(out) == 0 {
		return "none"
	}
	if v6 > 0 {
		out = append(out, fmt.Sprintf("%d of them IPv6", v6))
	}
	return strings.Join(out, ", ")
}

// path says how two machines are connected.
func path(pc *webrtc.PeerConnection) string {
	p, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || p == nil {
		return "unknown"
	}
	if p.Local.Typ == webrtc.ICECandidateTypeRelay || p.Remote.Typ == webrtc.ICECandidateTypeRelay {
		return "relayed"
	}
	return "direct"
}

// way is path with the details for the log.
func way(pc *webrtc.PeerConnection) string {
	s := path(pc)
	p, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || p == nil {
		return s
	}
	s += fmt.Sprintf(" (%s to %s, %s", p.Local.Typ, p.Remote.Typ, p.Local.Protocol)
	if strings.Contains(p.Local.Address, ":") {
		s += ", IPv6"
	}
	return s + "), round trip " + ms(trip(pc))
}

// noteStates logs what becomes of a connection.
func noteStates(who string, st webrtc.PeerConnectionState, since *time.Time) {
	t := time.Now()
	switch st {
	case webrtc.PeerConnectionStateDisconnected:
		logf("%s: nothing arrives any more, after %v", who, t.Sub(*since).Round(time.Second))
	case webrtc.PeerConnectionStateConnected:
		logf("%s: line up, after %v", who, t.Sub(*since).Round(100*time.Millisecond))
	case webrtc.PeerConnectionStateFailed:
		logf("%s: line given up, after %v", who, t.Sub(*since).Round(time.Second))
	default:
		return
	}
	*since = t
}

// bare is an error without the names of files.
func bare(err error) error {
	var p *fs.PathError
	if errors.As(err, &p) {
		return fmt.Errorf("%s: %w", p.Op, p.Err)
	}
	return err
}

const tellEvery = time.Minute

// tally is what went over the line since it was last told.
type tally struct {
	since   time.Time
	last    time.Time
	n       int
	bytes   int
	gap     time.Duration // the longest without anything
	extra   func() string
	started time.Time
	total   int
}

func newTally(extra func() string) *tally {
	t := time.Now()
	return &tally{since: t, last: t, started: t, extra: extra}
}

func (t *tally) add(bytes int) {
	now := time.Now()
	t.gap = max(t.gap, now.Sub(t.last))
	t.last = now
	t.n++
	t.bytes += bytes
	t.total += bytes
}

// due says once a minute what has gone over the line, or "".
func (t *tally) due() string {
	took := time.Since(t.since)
	if took < tellEvery {
		return ""
	}
	s := fmt.Sprintf("%d pictures, %d KB in %v, longest pause %v", t.n, t.bytes/1000, took.Round(time.Second), t.gap.Round(100*time.Millisecond))
	if t.extra != nil {
		s += ", " + t.extra()
	}
	t.since, t.n, t.bytes, t.gap = time.Now(), 0, 0, 0
	return s
}
