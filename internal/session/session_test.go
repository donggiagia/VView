package session

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/server"
	"vview/internal/wake"
)

const pass = "abc23456"

type sink struct {
	mu sync.Mutex
	ev []input.Event
}

func (s *sink) Apply(e input.Event, _ screen.Monitor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ev = append(s.ev, e)
	return nil
}

func (s *sink) last() (e input.Event, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n = len(s.ev); n > 0 {
		e = s.ev[n-1]
	}
	return
}

type board struct {
	mu   sync.Mutex
	n    uint32
	text string
}

func (b *board) Seq() uint32          { b.mu.Lock(); defer b.mu.Unlock(); return b.n }
func (b *board) Get() (string, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.text, nil }
func (b *board) Set(s string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.text = s
	b.n++
	return nil
}

type rig struct {
	t      *testing.T
	url    string
	host   *Host
	id     string
	screen *screen.Fake
	sink   *sink
	clip   *board
	mu     sync.Mutex
	wire   []proto.Msg
	dir    string
	items  *items
	forced chan bool
}

func key() ed25519.PrivateKey { _, k, _ := ed25519.GenerateKey(nil); return k }

func newRig(t *testing.T) *rig { return newRigWith(t, server.Options{}) }

// newRigWith shares a fake screen through its own server, or through the one at
// VVIEW_TEST_SERVER. A few tests at a time there: a server limits new IDs.
func newRigWith(t *testing.T, o server.Options) *rig {
	url := os.Getenv("VVIEW_TEST_SERVER")
	if url == "" {
		o.Quiet, o.ConnectsPerMinute = true, 1000
		srv, err := server.New(o)
		if err != nil {
			t.Fatal(err)
		}
		hs := httptest.NewServer(srv.Handler())
		t.Cleanup(func() { srv.Close(); hs.Close() })
		url = strings.Replace(hs.URL, "http", "ws", 1)
	}
	r := &rig{t: t, url: url, sink: &sink{}, clip: &board{}, dir: t.TempDir(), items: newItems(), forced: make(chan bool, 1),
		screen: screen.NewFake(screen.Monitor{W: 640, H: 480, Primary: true}, screen.Monitor{X: 640, W: 320, H: 200})}
	r.host = NewHost(HostOptions{Password: func() string { return pass }, Input: r.sink, Clip: r.clip,
		OnItem: r.items.add, Save: into(&r.dir), Audio: fakeSound,
		Restart:   func(force bool) error { r.forced <- force; return nil },
		NewScreen: func() (screen.Source, error) { return r.screen, nil }})
	c, err := relay.Dial(context.Background(), r.url, key(), proto.RoleHost)
	if err != nil {
		t.Fatal(err)
	}
	c.Trace = r.trace
	r.id = c.ID
	ctx, cancel := context.WithCancel(context.Background())
	go r.host.Serve(ctx, c)
	t.Cleanup(func() { r.host.Disconnect(); cancel(); c.Close() })
	return r
}

// into takes every file, putting it in a folder.
func into(dir *string) func(context.Context, Item) Answer {
	return func(_ context.Context, it Item) Answer { return Answer{Path: filepath.Join(*dir, it.Name)} }
}

func (r *rig) trace(m proto.Msg) { r.mu.Lock(); r.wire = append(r.wire, m); r.mu.Unlock() }

type view struct {
	*Viewer
	mu    sync.Mutex
	img   *image.RGBA
	mons  []screen.Monitor
	cur   int
	block int
	clip  *board
	ctls  []Ctl
	dir   string
	items *items
	sound [][]byte
}

func (r *rig) connect(k ed25519.PrivateKey, pw string) (*view, error) {
	c, err := relay.Dial(context.Background(), r.url, k, proto.RoleViewer)
	if err != nil {
		r.t.Fatal(err)
	}
	c.Trace = r.trace
	w := &view{clip: &board{}, block: -1, dir: r.t.TempDir(), items: newItems()}
	ready := make(chan struct{})
	v, err := Connect(context.Background(), c, r.id, pw, ViewerOptions{Clip: w.clip,
		OnItem: w.items.add, Save: into(&w.dir),
		OnAudio: func(b []byte) { w.mu.Lock(); w.sound = append(w.sound, b); w.mu.Unlock() },
		OnFrame: func(b []byte) {
			<-ready
			f, err := screen.ParseFrame(b)
			if err != nil {
				r.t.Error(err)
				return
			}
			w.mu.Lock()
			if w.img == nil || w.img.Rect.Dx() != f.W || w.img.Rect.Dy() != f.H {
				w.img = image.NewRGBA(image.Rect(0, 0, f.W, f.H))
			}
			screen.Apply(w.img, f)
			w.mu.Unlock()
			w.Send(Ctl{T: CAck, N: f.Seq})
		},
		OnCtl: func(c Ctl) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.ctls = append(w.ctls, c)
			switch c.T {
			case CMons:
				w.mons, w.cur = c.Mons, c.I
			case CBlocked:
				w.block = c.I
			}
		}})
	if err != nil {
		return nil, err
	}
	w.Viewer = v
	close(ready)
	r.t.Cleanup(v.Close)
	return w, nil
}

func wait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("timed out waiting for: %s", what)
}

func (w *view) shows(c color.RGBA, x, y int) func() bool {
	return func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.img == nil || !(image.Point{X: x, Y: y}).In(w.img.Rect) {
			return false
		}
		p := w.img.RGBAAt(x, y)
		near := func(a, b uint8) bool { return max(a, b)-min(a, b) < 25 }
		return near(p.R, c.R) && near(p.G, c.G) && near(p.B, c.B)
	}
}

func TestSessionEndToEnd(t *testing.T) {
	r := newRig(t)
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	red := color.RGBA{220, 30, 30, 255}
	r.screen.Fill(image.Rect(100, 100, 200, 200), red)
	wait(t, "picture", v.shows(red, 150, 150))
	wait(t, "monitor list", func() bool { v.mu.Lock(); defer v.mu.Unlock(); return len(v.mons) == 3 && v.mons[2].All })

	v.Send(Ctl{T: CInput, E: &input.Event{T: input.Key, Code: "KeyA", Down: true}})
	wait(t, "key press", func() bool { e, _ := r.sink.last(); return e.Code == "KeyA" && e.Down })

	r.clip.Set("chào từ máy chủ")
	wait(t, "clipboard to viewer", func() bool { s, _ := v.clip.Get(); return s == "chào từ máy chủ" })
	v.clip.Set("chào từ máy khách")
	wait(t, "clipboard to host", func() bool { s, _ := r.clip.Get(); return s == "chào từ máy khách" })

	v.Send(Ctl{T: CMonitor, I: 1})
	wait(t, "second monitor", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.cur == 1 && v.img.Rect.Dx() == 320
	})
	r.screen.Resize(500, 400) // the second monitor is unplugged too
	wait(t, "new resolution", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return len(v.mons) == 1 && v.img.Rect.Dx() == 500
	})

	r.screen.SetErr(screen.ErrBlocked)
	wait(t, "blocked notice", func() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.block == 1 })
	r.screen.SetErr(nil)
	wait(t, "unblocked notice", func() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.block == 0 })

	v.Send(Ctl{T: CInput, E: &input.Event{T: input.Key, Code: "ShiftLeft", Down: true}})
	wait(t, "shift held", func() bool { e, _ := r.sink.last(); return e.Code == "ShiftLeft" && e.Down })
	v.Close()
	wait(t, "shift let go", func() bool { e, _ := r.sink.last(); return e.Code == "ShiftLeft" && !e.Down })
	wait(t, "session gone", func() bool { return r.host.Active() == "" })
}

func TestWakeKeyReachesTheViewer(t *testing.T) {
	r := newRig(t)
	var now atomic.Value
	now.Store(wake.NewKey())
	r.host.opt.Wake = func() string { return now.Load().(string) }
	c, err := relay.Dial(context.Background(), r.url, key(), proto.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 4)
	v, err := Connect(context.Background(), c, r.id, pass, ViewerOptions{OnFrame: func([]byte) {}, OnCtl: func(c Ctl) {
		if c.T == CWake {
			t.Error("the key goes to the page")
		}
	}, OnWake: func(k string) { got <- k }})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	for _, want := range []string{now.Load().(string), "", wake.NewKey()} {
		if want != now.Load().(string) {
			now.Store(want)
			r.host.TellWake()
		}
		select {
		case k := <-got:
			if k != want {
				t.Fatalf("got %q, want %q", k, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no key")
		}
	}
}

func TestWrongPasswordThenLocked(t *testing.T) {
	r := newRig(t)
	k := key()
	for i := 0; i < 5; i++ {
		if _, err := r.connect(k, "saimatkhau"); err != ErrWrongPassword {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	var l LockedError
	if _, err := r.connect(key(), pass); !errors.As(err, &l) || l.Wait < 4*time.Minute {
		t.Fatalf("got %v", err)
	}
}

func TestSecondViewerBusyAndSameViewerReturns(t *testing.T) {
	r := newRig(t)
	k := key()
	a, err := r.connect(k, pass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.connect(key(), pass); err != ErrBusy {
		t.Fatalf("got %v", err)
	}
	b, err := r.connect(k, pass)
	if err != nil {
		t.Fatalf("same machine could not come back: %v", err)
	}
	wait(t, "old session closed", func() bool {
		select {
		case <-a.Done():
			return true
		default:
			return false
		}
	})
	wait(t, "picture", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.img != nil })
}

// The way to the other machine may be closed although the server reaches it.
func TestNoWayThrough(t *testing.T) {
	r := newRig(t)
	relayOnly = true // and there is no relay
	was := noPathAfter
	noPathAfter = 500 * time.Millisecond
	defer func() { relayOnly, noPathAfter = false, was }()
	if v, err := r.connect(key(), pass); err != ErrNoPath || v != nil {
		t.Fatalf("got %v, %v", v, err)
	}
}

// A viewer whose line has gone silent makes another connection alongside. If
// that comes to nothing the old one must still be there.
func TestOldSessionStaysUntilTheNewOneWorks(t *testing.T) {
	r := newRig(t)
	k := key()
	a, err := r.connect(k, pass)
	if err != nil {
		t.Fatal(err)
	}
	relayOnly = true
	was := noPathAfter
	noPathAfter = 500 * time.Millisecond
	_, err = r.connect(k, pass)
	relayOnly, noPathAfter = false, was
	if err != ErrNoPath {
		t.Fatalf("got %v", err)
	}
	select {
	case <-a.Done():
		t.Fatal("the old session has ended")
	case <-time.After(time.Second):
	}
	if r.host.Active() == "" {
		t.Fatal("the host has dropped the session")
	}
	a.mu.Lock()
	a.img = nil
	a.mu.Unlock()
	a.Send(Ctl{T: CMonitor, I: 1})
	wait(t, "picture", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.cur == 1 })
}

func TestHostDisconnectIsOnPurpose(t *testing.T) {
	r := newRig(t)
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	r.host.Disconnect()
	select {
	case <-v.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("viewer not told")
	}
	if v.Err() != nil {
		t.Fatalf("got %v, want a clean end", v.Err())
	}
}

func TestOfflineAndBadID(t *testing.T) {
	r := newRig(t)
	id := r.id
	r.id = "100000001"
	if _, err := r.connect(key(), pass); err != ErrOffline {
		t.Fatalf("got %v", err)
	}
	r.id = "12"
	if _, err := r.connect(key(), pass); err != proto.ErrInvalidID {
		t.Fatalf("got %v", err)
	}
	r.id = id
}

func TestNothingReadableOnTheWire(t *testing.T) {
	r := newRig(t)
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.wire) < 7 {
		t.Fatalf("only %d messages traced", len(r.wire))
	}
	for _, m := range r.wire {
		for _, bad := range []string{pass, "candidate", "fingerprint", "v=0"} {
			if bytes.Contains(m.Data, []byte(bad)) {
				t.Errorf("message %s leaks %q", m.Type, bad)
			}
		}
		// packet.D is base64 in JSON; look inside it as well.
		var k packet
		if json.Unmarshal(m.Data, &k) == nil && (bytes.Contains(k.D, []byte(pass)) || bytes.Contains(k.D, []byte("fingerprint"))) {
			t.Errorf("packet %s leaks a secret", k.K)
		}
	}
}

func TestThroughTurnOnly(t *testing.T) {
	relayOnly = true
	defer func() { relayOnly = false }()
	r := newRigWith(t, server.Options{TurnAddr: "127.0.0.1:0", PublicIP: "127.0.0.1", AllowPrivatePeers: true})
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	red := color.RGBA{220, 30, 30, 255}
	r.screen.Fill(image.Rect(100, 100, 200, 200), red)
	wait(t, "picture through TURN", v.shows(red, 150, 150))
}

// A server that answers only some network adapters, as on most real machines,
// must not hold up the connection until the rest time out.
func TestDescribeDoesNotWaitForDeadAdapters(t *testing.T) {
	s, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	go func() {
		b := make([]byte, 1500)
		for first := ""; ; {
			n, from, err := s.ReadFrom(b)
			if err != nil {
				return
			}
			if first == "" {
				first = from.String()
			}
			m := &stun.Message{Raw: append([]byte(nil), b[:n]...)}
			if first != from.String() || m.Decode() != nil {
				continue
			}
			u := from.(*net.UDPAddr)
			r := stun.MustBuild(m, stun.BindingSuccess, &stun.XORMappedAddress{IP: net.IPv4(203, 0, 113, 9), Port: u.Port})
			s.WriteTo(r.Raw, from)
		}
	}()
	pc, err := newPeer([]proto.ICE{{URLs: []string{"stun:" + s.LocalAddr().String(), "stun:127.0.0.1:9"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	pc.CreateDataChannel("x", nil)
	offer, _ := pc.CreateOffer(nil)
	begin := time.Now()
	b, err := describe(pc, offer)
	if err != nil || !strings.Contains(string(b), "203.0.113.9") {
		t.Fatalf("%v: %s", err, b)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

// Closing a connection can take 20 seconds: Windows gives up that slowly on a
// relay address that leads nowhere. Nobody must have to wait for that.
func TestEndDoesNotWaitForSlowClose(t *testing.T) {
	var closing sync.WaitGroup
	real := closePeer
	closePeer = func(pc *webrtc.PeerConnection) {
		closing.Add(1)
		defer closing.Done()
		time.Sleep(3 * time.Second)
		real(pc)
	}
	defer func() { closing.Wait(); closePeer = real }()

	r := newRig(t)
	k := key()
	v, err := r.connect(k, pass)
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	v.Close()
	wait(t, "session gone", func() bool { return r.host.Active() == "" })
	if d := time.Since(begin); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
	if _, err := r.connect(key(), pass); err != nil {
		t.Fatalf("the next viewer: %v", err)
	}
}

func TestLoopbackOnlyOfferedWithoutNetwork(t *testing.T) {
	const sdp = "v=0\r\n" +
		"a=candidate:1 1 udp 9 127.0.0.1 5000 typ host\r\n" +
		"a=candidate:2 1 udp 9 ::1 5001 typ host\r\n"
	const lan = "a=candidate:3 1 udp 9 192.168.1.5 5002 typ host\r\n"
	const relay = "a=candidate:4 1 udp 9 127.0.0.1 5003 typ relay raddr 0.0.0.0 rport 0\r\n"
	if got := dropLoopback(sdp + relay); got != sdp+relay {
		t.Fatalf("nothing else to reach it by: %q", got)
	}
	if got := dropLoopback(sdp + lan + relay); got != "v=0\r\n"+lan+relay {
		t.Fatalf("got %q", got)
	}
}
