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
	CCaps    = "caps"   // host → viewer: S lists what this version can do
	CChat    = "chat"   // both ways: S
	CAudio   = "audio"  // viewer → host: I=1 send sound; host → viewer: it stopped, S says why
	CWatch   = "watch"  // viewer → host: I=0 stops the pictures for a while, I=1 goes on
	CSAS     = "sas"    // viewer → host: press Ctrl+Alt+Del; host → viewer: S is what went wrong
	CRestart = "reboot" // viewer → host: I=1 closes programs by force; host → viewer: S is what went wrong, if anything
)

// caps is what this version offers. Older versions send nothing, and close
// the channels they do not know.
const caps = "chat file audio reboot"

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

func newPeer(servers []proto.ICE) (*webrtc.PeerConnection, error) {
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(5*time.Second, 12*time.Second, 2*time.Second)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetIncludeLoopbackCandidate(true)
	se.LoggerFactory = &logging.DefaultLoggerFactory{Writer: io.Discard, DefaultLogLevel: logging.LogLevelDisabled}
	cfg := webrtc.Configuration{}
	if relayOnly {
		cfg.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	for _, s := range servers {
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{URLs: s.URLs, Username: s.User, Credential: s.Pass})
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(cfg)
}

// closePeer is replaced in a test.
var closePeer = func(pc *webrtc.PeerConnection) { pc.Close() }

// discard closes a connection without waiting, which can take 20 seconds when
// a relay address leads nowhere, as IPv6 does on many networks.
func discard(pc *webrtc.PeerConnection) { go closePeer(pc) }

const (
	gatherLimit  = 4 * time.Second        // a dead STUN server must not block us
	gatherSettle = 250 * time.Millisecond // for further addresses once one is good enough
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

func logf(f string, a ...any) { log.Printf(f, a...) }

// dropLoopback leaves out this machine's loopback addresses when it has others.
// They mean nothing to another machine, and a relay takes a round trip to
// refuse each one, over and over, while better addresses wait their turn.
func dropLoopback(sdp string) string {
	var kept strings.Builder
	others := false
	for line := range strings.Lines(sdp) {
		// a=candidate:<foundation> <component> <protocol> <priority> <address> <port> typ <type>
		if f := strings.Fields(line); len(f) > 7 && strings.HasPrefix(f[0], "a=candidate:") && f[7] == "host" {
			if ip := net.ParseIP(f[4]); ip != nil && ip.IsLoopback() {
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
