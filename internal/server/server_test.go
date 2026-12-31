package server

import (
	"context"
	"crypto/ed25519"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"vview/internal/proto"
)

type peer struct {
	t  *testing.T
	ws *websocket.Conn
	id string
}

func newKey() ed25519.PrivateKey { _, k, _ := ed25519.GenerateKey(nil); return k }

// start runs a server. With VVIEW_TEST_SERVER set to the address of another
// implementation, such as the one in cloudflare/, the tests check that instead.
func start(t *testing.T, opt Options) (string, *Server) {
	if other := os.Getenv("VVIEW_TEST_SERVER"); other != "" {
		if opt.ConnectsPerMinute != 0 || opt.TurnAddr != "" {
			t.Skip("needs its own settings")
		}
		return other, &Server{closed: make(chan struct{})}
	}
	opt.Quiet = true
	s, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(func() { s.Close(); h.Close() })
	return "ws" + strings.TrimPrefix(h.URL, "http") + "/ws", s
}

func (p *peer) send(m proto.Msg) {
	p.t.Helper()
	ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	if err := wsjson.Write(ctx, p.ws, m); err != nil {
		p.t.Fatal(err)
	}
}

func (p *peer) recv() proto.Msg {
	p.t.Helper()
	ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	var m proto.Msg
	if err := wsjson.Read(ctx, p.ws, &m); err != nil {
		p.t.Fatal(err)
	}
	return m
}

func (p *peer) silent() {
	p.t.Helper()
	ctx, c := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer c()
	var m proto.Msg
	if err := wsjson.Read(ctx, p.ws, &m); err == nil {
		p.t.Fatalf("unexpected message %+v", m)
	}
}

func raw(t *testing.T, url string, signKey, pubKey ed25519.PrivateKey, role string) (*peer, proto.Msg) {
	t.Helper()
	ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	p := &peer{t: t, ws: ws}
	p.send(proto.Msg{Type: proto.THello, Role: role, Pub: pubKey.Public().(ed25519.PublicKey)})
	ch := p.recv()
	p.send(proto.Msg{Type: proto.TAuth, Sig: proto.SignAuth(signKey, ch.Nonce, role)})
	return p, p.recv()
}

func join(t *testing.T, url string, k ed25519.PrivateKey, role string) *peer {
	t.Helper()
	p, m := raw(t, url, k, k, role)
	if m.Type != proto.TWelcome {
		t.Fatalf("got %+v", m)
	}
	p.id = m.ID
	return p
}

func TestSameKeyKeepsID(t *testing.T) {
	f := filepath.Join(t.TempDir(), "ids.json")
	k := newKey()
	url, s := start(t, Options{DataFile: f})
	a := join(t, url, k, proto.RoleHost).id
	b := join(t, url, newKey(), proto.RoleHost).id
	if _, err := proto.ParseID(a); err != nil || a == b {
		t.Fatalf("bad ids %q %q", a, b)
	}
	s.Close()
	url, _ = start(t, Options{DataFile: f})
	if got := join(t, url, k, proto.RoleHost).id; got != a {
		t.Fatalf("ID changed from %s to %s", a, got)
	}
}

// A machine that knows its ID can be called: nobody may hear "offline" then.
func TestOnlineOnceWelcome(t *testing.T) {
	url, s := start(t, Options{})
	if s.hosts == nil {
		t.Skip("looks inside this server")
	}
	for range 29 {
		id := join(t, url, newKey(), proto.RoleHost).id
		s.mu.Lock()
		on := s.hosts[id] != nil
		s.mu.Unlock()
		if !on {
			t.Fatal("welcomed before it could be called")
		}
	}
}

func TestBadSignatureRejected(t *testing.T) {
	url, _ := start(t, Options{})
	if _, m := raw(t, url, newKey(), newKey(), proto.RoleHost); m.Err != proto.ErrAuth {
		t.Fatalf("got %+v", m)
	}
}

func pair(t *testing.T, url string) (h, v *peer, sid string) {
	h, v = join(t, url, newKey(), proto.RoleHost), join(t, url, newKey(), proto.RoleViewer)
	v.send(proto.Msg{Type: proto.TConnect, Target: h.id})
	c, in := v.recv(), h.recv()
	if c.Type != proto.TConnected || in.Type != proto.TIncoming || c.SID == "" || c.SID != in.SID || in.From != v.id || in.Src == "" {
		t.Fatalf("connect: %+v / %+v", c, in)
	}
	return h, v, c.SID
}

func TestRelayBetweenPeers(t *testing.T) {
	url, _ := start(t, Options{})
	h, v, sid := pair(t, url)
	v.send(proto.Msg{Type: proto.TRelay, SID: sid, Data: []byte("a")})
	if m := h.recv(); string(m.Data) != "a" {
		t.Fatalf("%+v", m)
	}
	h.send(proto.Msg{Type: proto.TRelay, SID: sid, Data: []byte("b")})
	if m := v.recv(); string(m.Data) != "b" {
		t.Fatalf("%+v", m)
	}
	v.ws.CloseNow()
	if m := h.recv(); m.Type != proto.TClose || m.SID != sid {
		t.Fatalf("%+v", m)
	}
}

func TestConnectOffline(t *testing.T) {
	url, _ := start(t, Options{})
	v := join(t, url, newKey(), proto.RoleViewer)
	v.send(proto.Msg{Type: proto.TConnect, Target: "123456789"})
	if m := v.recv(); m.Err != proto.ErrOffline {
		t.Fatalf("%+v", m)
	}
}

func TestConnectRateLimit(t *testing.T) {
	url, _ := start(t, Options{ConnectsPerMinute: 3})
	v := join(t, url, newKey(), proto.RoleViewer)
	for i := 0; i < 4; i++ {
		v.send(proto.Msg{Type: proto.TConnect, Target: "123456789"})
		want := proto.ErrOffline
		if i == 3 {
			want = proto.ErrRate
		}
		if m := v.recv(); m.Err != want {
			t.Fatalf("%d: %+v", i, m)
		}
	}
}

func TestTurnOnlyForHost(t *testing.T) {
	url, _ := start(t, Options{TurnAddr: "127.0.0.1:0", PublicIP: "127.0.0.1", AllowPrivatePeers: true})
	h, v, sid := pair(t, url)
	h.send(proto.Msg{Type: proto.TTurn, SID: sid})
	if m := h.recv(); m.Type != proto.TTurn || len(m.ICE) != 2 || m.ICE[1].User == "" {
		t.Fatalf("%+v", m)
	}
	v.send(proto.Msg{Type: proto.TTurn, SID: sid})
	v.silent() // closes the socket on timeout, so it comes last
}

func TestStrangerCannotInjectIntoSession(t *testing.T) {
	url, _ := start(t, Options{})
	h, _, sid := pair(t, url)
	x := join(t, url, newKey(), proto.RoleViewer)
	x.send(proto.Msg{Type: proto.TRelay, SID: sid, Data: []byte("evil")})
	x.send(proto.Msg{Type: proto.TClose, SID: sid})
	h.silent()
}

func TestReconnectReplacesStaleHost(t *testing.T) {
	url, _ := start(t, Options{})
	k := newKey()
	join(t, url, k, proto.RoleHost)
	h2 := join(t, url, k, proto.RoleHost)
	time.Sleep(100 * time.Millisecond) // let the old socket finish dropping
	v := join(t, url, newKey(), proto.RoleViewer)
	v.send(proto.Msg{Type: proto.TConnect, Target: h2.id})
	if m := v.recv(); m.Type != proto.TConnected {
		t.Fatalf("%+v", m)
	}
	if m := h2.recv(); m.Type != proto.TIncoming {
		t.Fatalf("%+v", m)
	}
}

const topicA, topicB = "AAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBB-"

func phone(t *testing.T, url, topics string) *peer {
	t.Helper()
	ctx, c := context.WithTimeout(context.Background(), 5*time.Second)
	defer c()
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	p := &peer{t: t, ws: ws}
	p.send(proto.Msg{Type: proto.TWatch, Topics: topics})
	return p
}

func TestWaking(t *testing.T) {
	url, _ := start(t, Options{})
	v, x := join(t, url, newKey(), proto.RoleViewer), join(t, url, newKey(), proto.RoleViewer)
	ring := func(topic string) { v.send(proto.Msg{Type: proto.TWake, Topic: topic, Data: []byte("call")}) }
	ring(topicB)
	if m := v.recv(); m.Err != proto.ErrNoPhone {
		t.Fatalf("%+v", m)
	}
	p, other := phone(t, url, topicA+" "+topicB), phone(t, url, topicA)
	time.Sleep(100 * time.Millisecond) // nothing says that a phone is there
	ring(topicB)
	if m := v.recv(); m.Type != proto.TRinging {
		t.Fatalf("%+v", m)
	}
	m := p.recv()
	if m.Type != proto.TWake || m.Topic != topicB || string(m.Data) != "call" || m.SID == "" {
		t.Fatalf("%+v", m)
	}
	x.send(proto.Msg{Type: proto.TWoke, SID: m.SID}) // is no phone
	p.send(proto.Msg{Type: proto.TWoke, SID: m.SID, Err: "clock"})
	if m := v.recv(); m.Type != proto.TWoke || m.Err != "clock" {
		t.Fatalf("%+v", m)
	}
	p.ws.CloseNow()
	time.Sleep(100 * time.Millisecond)
	ring(topicB)
	if m := v.recv(); m.Err != proto.ErrNoPhone {
		t.Fatalf("%+v", m)
	}
	ring("short")
	if m := v.recv(); m.Err != proto.ErrBad {
		t.Fatalf("%+v", m)
	}
	other.silent()
	if m := phone(t, url, "short").recv(); m.Err != proto.ErrBad {
		t.Fatalf("%+v", m)
	}
}

func TestSourceKey(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "::ffff:203.0.113.9": "203.0.113.9",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2::1": "2001:db8:1:2::/64", "?": "?",
	} {
		if got := sourceKey(in); got != want {
			t.Errorf("sourceKey(%s) = %s", in, got)
		}
	}
}
