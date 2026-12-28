// Package session runs a remote-control session between two machines.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/screen"
)

// Ctl is a control message on the "ctl" channel.
type Ctl struct {
	T    string           `json:"t"`
	E    *input.Event     `json:"e,omitempty"`
	N    uint32           `json:"n,omitempty"`
	I    int              `json:"i,omitempty"`
	S    string           `json:"s,omitempty"`
	Mons []screen.Monitor `json:"mons,omitempty"`
}

// Control message types.
const (
	CInput   = "in"     // viewer → host: E
	CRelease = "rel"    // viewer → host: let go of every key and button
	CAck     = "ack"    // viewer → host: frame N is on screen
	CMonitor = "mon"    // viewer → host: watch monitor I
	CMons    = "mons"   // host → viewer: Mons, current I
	CCursor  = "cursor" // host → viewer: S
	CBlocked = "block"  // host → viewer: I=1 desktop not accessible, 0 fine
	CRefused = "refuse" // host → viewer: input blocked by Windows
	CClip    = "clip"   // both ways: S
	CBye     = "bye"    // both ways: ended on purpose
	CCaps    = "caps"   // both ways: S lists what this version can do
	CChat    = "chat"   // both ways: S
	CAudio   = "audio"  // viewer → host: I=1 send sound; host → viewer: it stopped, S says why
	CWatch   = "watch"  // viewer → host: I=0 stops the pictures for a while, I=1 goes on
	CSAS     = "sas"    // viewer → host: press Ctrl+Alt+Del; host → viewer: S is what went wrong
	CRestart = "reboot" // viewer → host: I=1 closes programs by force; host → viewer: S is what went wrong, if anything
)

// caps is what this version offers. Older versions send nothing, and close
// the channels they do not know.
const caps = "chat file audio reboot"

// What a viewer says it can do: moving parts of its picture, and showing PNG.
const (
	capMove = "move"
	capPNG  = "png"
)

// CapSecure, followed by an ID, names where this machine's sign-in, lock and
// UAC screens can be seen and used, with the same password.
const CapSecure = "secure:"

// Errors a viewer can meet.
var (
	ErrWrongPassword = errors.New("Sai mật khẩu")
	ErrOffline       = errors.New("Máy kia không trực tuyến hoặc sai ID")
	ErrBusy          = errors.New("Máy kia đang được người khác điều khiển")
	ErrSignIn        = errors.New("Bạn cần đăng nhập trước khi điều khiển máy khác")
	ErrRate          = errors.New("Thử quá nhiều lần, chờ một phút rồi kết nối lại")
	ErrNoPath        = errors.New("Không mở được đường truyền giữa hai máy")
	ErrLost          = errors.New("Mất kết nối")
)

// LockedError says how long the host refuses attempts.
type LockedError struct{ Wait time.Duration }

func (e LockedError) Error() string {
	return fmt.Sprintf("Sai mật khẩu nhiều lần, máy kia tạm khóa. Thử lại sau %d phút", int((e.Wait+time.Minute-1)/time.Minute))
}

// packet is a handshake step carried opaquely by the rendezvous server.
type packet struct {
	K    string `json:"k"`
	D    []byte `json:"d,omitempty"`
	Err  string `json:"err,omitempty"`
	Wait int    `json:"wait,omitempty"` // seconds
}

const (
	pkA    = "a" // viewer's PAKE message
	pkB    = "b" // host's PAKE message
	pkC    = "c" // viewer's proof
	pkD    = "d" // host's proof
	pkE    = "e" // sealed: ICE servers, then offer, then answer
	pkFail = "x"
)

const (
	chunk    = 32 << 10
	maxCtl   = 4 << 20
	maxVideo = 64 << 20
)

// pipe carries whole messages over a data channel in small chunks. The first
// byte of a chunk is 1 on a message's last chunk.
type pipe struct {
	dc  *webrtc.DataChannel
	mu  sync.Mutex
	buf []byte
	max int
}

func (p *pipe) send(b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		n := min(len(b), chunk)
		c := make([]byte, 1+n)
		copy(c[1:], b[:n])
		b = b[n:]
		if len(b) == 0 {
			c[0] = 1
		}
		if err := p.dc.Send(c); err != nil {
			return err
		}
		if len(b) == 0 {
			return nil
		}
	}
}

func (p *pipe) sendCtl(c Ctl) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return p.send(b)
}

// add feeds a chunk and returns a message once complete. It is called from
// one goroutine only.
func (p *pipe) add(c []byte) ([]byte, error) {
	if len(c) == 0 || len(p.buf)+len(c) > p.max {
		return nil, errors.New("bad chunk")
	}
	p.buf = append(p.buf, c[1:]...)
	if c[0] == 0 {
		return nil, nil
	}
	m := p.buf
	p.buf = nil
	return m, nil
}

// relayOnly forces traffic through TURN. For tests.
var relayOnly = false

// minCwnd is the least that SCTP keeps under way, whatever it loses.
var minCwnd uint32 = 64 << 10

// fakeNet, when set, stands in for the network. For tests.
var fakeNet func() transport.Net

const (
	// weakAfter is how long nothing may arrive before the line counts as weak
	// and another way is looked for, and lostAfter how much longer the old one
	// may still come back.
	weakAfter = 4 * time.Second
	lostAfter = 24 * time.Second
	alive     = 1500 * time.Millisecond
)

// newPeer makes one end of a connection. An early one looks for its own
// addresses right away, before there is a description to answer.
func newPeer(servers []proto.ICE, early bool) (*webrtc.PeerConnection, error) {
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(weakAfter, lostAfter, alive)
	// A direct way is better than the relay, but not worth two seconds.
	se.SetSrflxAcceptanceMinWait(150 * time.Millisecond)
	se.SetPrflxAcceptanceMinWait(300 * time.Millisecond)
	if !relayOnly {
		se.SetRelayAcceptanceMinWait(900 * time.Millisecond)
	}
	// Made for bulk data, the defaults wait a second or more after a loss and,
	// after an outage, up to a minute before trying again. pace, not the
	// congestion window, keeps the queues short.
	se.SetSCTPRTOMin(300 * time.Millisecond)
	se.SetSCTPRTOMax(1500 * time.Millisecond)
	se.SetSCTPMinCwnd(minCwnd)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetIncludeLoopbackCandidate(true)
	se.LoggerFactory = &logging.DefaultLoggerFactory{Writer: io.Discard, DefaultLogLevel: logging.LogLevelDisabled}
	if n, err := newNet(); err == nil {
		se.SetNet(n)
	}
	cfg := webrtc.Configuration{}
	if relayOnly {
		cfg.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	for _, s := range servers {
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{URLs: s.URLs, Username: s.User, Credential: s.Pass})
	}
	if early {
		cfg.ICECandidatePoolSize = 1
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(cfg)
}

// closePeer is replaced in a test.
var closePeer = func(pc *webrtc.PeerConnection) { pc.Close() }

// discard closes a connection without waiting, which can take 20 seconds when
// a relay address leads nowhere, as IPv6 does on many networks.
func discard(pc *webrtc.PeerConnection) { go closePeer(pc) }

const (
	gatherLimit  = 4 * time.Second       // a dead STUN server must not block us
	gatherSettle = 80 * time.Millisecond // for further addresses once one is good enough
	lateAfter    = 1200 * time.Millisecond
)

// describe gathers addresses and returns the local description. Gathering only
// completes after every network adapter has had its answer or timed out, and
// most machines have one that leads nowhere. So it stops shortly after finding
// the farthest-reaching kind of address the servers can give.
func describe(pc *webrtc.PeerConnection, d webrtc.SessionDescription) ([]byte, error) {
	want := webrtc.ICECandidateTypeSrflx
	for _, s := range pc.GetConfiguration().ICEServers {
		if s.Username != "" {
			want = webrtc.ICECandidateTypeRelay
		}
	}
	found := make(chan struct{}, 1)
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil && c.Typ == want {
			select {
			case found <- struct{}{}:
			default:
			}
		}
	})
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(d); err != nil {
		return nil, err
	}
	limit := time.After(gatherLimit)
	select {
	case <-done:
	case <-limit:
	case <-found:
		select {
		case <-done:
		case <-time.After(gatherSettle):
		}
	}
	out := *pc.LocalDescription()
	out.SDP = dropLoopback(out.SDP)
	return json.Marshal(out)
}

// candidate is an address in a description.
// a=candidate:<foundation> <component> <protocol> <priority> <address> <port> typ <type>
type candidate struct {
	line string
	ip   net.IP
	typ  string
}

func parseCandidate(line string) (c candidate, ok bool) {
	f := strings.Fields(line)
	if len(f) < 8 || !strings.HasPrefix(f[0], "a=candidate:") {
		return c, false
	}
	return candidate{strings.TrimSpace(line), net.ParseIP(f[4]), f[7]}, true
}

var carrier = net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

// private says whether an address means something in one network only.
func (c candidate) private() bool {
	return c.typ == "host" && c.ip != nil && private(c.ip)
}

func private(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || carrier.Contains(ip)
}

// split takes the addresses out of a description. Those worth trying at once
// come first; late are the private ones of a machine in another network. A
// relay takes a round trip to refuse each of those, over and over, during which
// nothing else is tried.
func split(theirs, mine string) (bare string, first, late []string) {
	public := map[string]bool{}
	for l := range strings.Lines(mine) {
		if c, ok := parseCandidate(l); ok && c.typ == "srflx" {
			public[c.ip.String()] = true
		}
	}
	var all []candidate
	know, same := false, false
	var out strings.Builder
	for l := range strings.Lines(theirs) {
		c, ok := parseCandidate(l)
		if !ok {
			if !strings.HasPrefix(l, "a=end-of-candidates") {
				out.WriteString(l)
			}
			continue
		}
		all = append(all, c)
		if c.typ == "srflx" {
			know = true
			same = same || public[c.ip.String()]
		}
	}
	near := same || !know || len(public) == 0
	for _, c := range all {
		if v := strings.TrimPrefix(c.line, "a="); near || !c.private() {
			first = append(first, v)
		} else {
			late = append(late, v)
		}
	}
	return out.String(), first, late
}

// tryAddresses has the connection try the other side's addresses.
func tryAddresses(pc *webrtc.PeerConnection, first, late []string) {
	add := func(list []string) {
		mid, line := "0", uint16(0)
		for _, c := range list {
			pc.AddICECandidate(webrtc.ICECandidateInit{Candidate: c, SDPMid: &mid, SDPMLineIndex: &line})
		}
	}
	add(first)
	if len(late) > 0 {
		time.AfterFunc(lateAfter, func() {
			switch pc.ICEConnectionState() {
			case webrtc.ICEConnectionStateNew, webrtc.ICEConnectionStateChecking:
				add(late)
			}
		})
	}
}

// path says how two machines are connected, for the log.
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

// trip is the time to the other side and back as the connection checks saw it.
func trip(pc *webrtc.PeerConnection) time.Duration {
	s, ok := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePairStats()
	if !ok {
		return 0
	}
	return time.Duration(s.CurrentRoundTripTime * float64(time.Second))
}

func logf(f string, a ...any) { log.Printf(f, a...) }

// dropLoopback leaves out this machine's loopback addresses when it has others.
// They mean nothing to another machine, and a relay takes a round trip to
// refuse each one, over and over, while better addresses wait their turn.
func dropLoopback(sdp string) string {
	var kept strings.Builder
	others := false
	for line := range strings.Lines(sdp) {
		if c, ok := parseCandidate(line); ok && c.typ == "host" {
			if c.ip != nil && c.ip.IsLoopback() {
				continue
			}
			others = true
		}
		kept.WriteString(line)
	}
	if !others {
		return sdp
	}
	return kept.String()
}
