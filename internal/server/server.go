// Package server implements the VView rendezvous server: it hands out IDs,
// tracks which hosts are online and forwards opaque handshake packets.
package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"vview/internal/proto"
)

// Options configures a Server.
type Options struct {
	DataFile string // where key → ID assignments are kept
	TurnAddr string // e.g. ":3478"; empty disables STUN/TURN
	PublicIP string // address clients reach the server at
	// AllowPrivatePeers lets TURN relay to private addresses. Only for LAN tests.
	AllowPrivatePeers bool
	// ConnectsPerMinute limits connection attempts per source address (default 20).
	ConnectsPerMinute int
	// Quiet turns off logging.
	Quiet bool
}

// Server is the rendezvous server.
type Server struct {
	opt     Options
	store   *store
	turn    *turnServer
	connect *limiter
	hello   *limiter
	newID   *limiter

	mu       sync.Mutex
	hosts    map[string]*conn
	sessions map[string]*session
	phones   map[*conn]bool   // waiting to wake machines
	rings    map[string]*conn // viewers that called, by what the phone answers with
	closed   chan struct{}
	once     sync.Once
}

type conn struct {
	ws   *websocket.Conn
	id   string
	role string
	src  string
	out  chan proto.Msg
	stop context.CancelFunc

	topics []string // of a phone
	ring   string   // the last call of a viewer; both under Server.mu
}

// maxPhones is how many phones one address may have waiting.
const maxPhones = 20

const rolePhone = "phone"

type session struct {
	sid          string
	viewer, host *conn
	turnUsers    []string
}

// New creates a server and starts STUN/TURN when configured.
func New(opt Options) (*Server, error) {
	if opt.ConnectsPerMinute == 0 {
		opt.ConnectsPerMinute = 20
	}
	st, err := openStore(opt.DataFile)
	if err != nil {
		return nil, err
	}
	s := &Server{
		opt: opt, store: st,
		connect:  newLimiter(opt.ConnectsPerMinute, time.Minute),
		hello:    newLimiter(120, time.Minute),
		newID:    newLimiter(30, time.Hour),
		hosts:    map[string]*conn{},
		sessions: map[string]*session{},
		phones:   map[*conn]bool{},
		rings:    map[string]*conn{},
		closed:   make(chan struct{}),
	}
	if opt.TurnAddr != "" && opt.PublicIP != "" {
		if s.turn, err = startTurn(opt); err != nil {
			return nil, err
		}
	}
	go s.sweep()
	return s, nil
}

func (s *Server) sweep() {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-t.C:
			s.connect.sweep()
			s.hello.sweep()
			s.newID.sweep()
			if s.turn != nil {
				s.turn.sweep()
			}
		}
	}
}

// Close drops every client and stops TURN.
func (s *Server) Close() {
	s.once.Do(func() {
		close(s.closed)
		s.mu.Lock()
		for _, c := range s.hosts {
			c.stop()
		}
		for _, ss := range s.sessions {
			ss.viewer.stop()
		}
		for c := range s.phones {
			c.stop()
		}
		s.mu.Unlock()
		if s.turn != nil {
			s.turn.close()
		}
	})
}

// Handler serves /ws and /healthz.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.serveWS)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	return mux
}

func (s *Server) logf(f string, a ...any) {
	if !s.opt.Quiet {
		log.Printf(f, a...)
	}
}

func token() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// sourceKey is the name under which attempts from an address are counted. One
// IPv6 customer owns a whole /64, so the lower half says nothing.
func sourceKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap().WithZone(""); a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	src, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		src = r.RemoteAddr
	}
	src = sourceKey(src)
	if !s.hello.allow(src) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxMessage)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &conn{ws: ws, src: src, out: make(chan proto.Msg, 128), stop: cancel}
	wel, ok := s.authenticate(ctx, c)
	if !ok {
		return
	}
	if c.role != rolePhone {
		c.send(wel) // waits in line until the machine can be called
	}
	if c.role == proto.RoleHost {
		s.mu.Lock()
		old := s.hosts[c.id]
		s.hosts[c.id] = c
		s.mu.Unlock()
		if old != nil {
			old.stop() // same machine reconnected; the old socket is stale
		}
		s.logf("host %s online", c.id)
	}
	defer s.drop(c)
	go c.writeLoop(ctx)
	msgs := newLimiter(600, 10*time.Second)
	for {
		var m proto.Msg
		if err := wsjson.Read(ctx, ws, &m); err != nil {
			return
		}
		if !msgs.allow("") {
			return
		}
		s.handle(c, m)
	}
}

// authenticate finds out who is calling and returns the answer to give.
func (s *Server) authenticate(ctx context.Context, c *conn) (wel proto.Msg, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	fail := func(code string) (proto.Msg, bool) {
		wsjson.Write(ctx, c.ws, proto.Msg{Type: proto.TError, Err: code})
		return proto.Msg{}, false
	}
	var h proto.Msg
	if wsjson.Read(ctx, c.ws, &h) != nil {
		return wel, false
	}
	if h.Type == proto.TWatch {
		if code := s.watch(c, h); code != "" {
			return fail(code)
		}
		return wel, true
	}
	if h.Type != proto.THello || (h.Role != proto.RoleHost && h.Role != proto.RoleViewer) {
		return fail(proto.ErrBad)
	}
	nonce := make([]byte, 32)
	rand.Read(nonce)
	if wsjson.Write(ctx, c.ws, proto.Msg{Type: proto.TChallenge, Nonce: nonce}) != nil {
		return wel, false
	}
	var a proto.Msg
	if wsjson.Read(ctx, c.ws, &a) != nil {
		return wel, false
	}
	if a.Type != proto.TAuth || !proto.VerifyAuth(h.Pub, nonce, a.Sig, h.Role) {
		return fail(proto.ErrAuth)
	}
	id, known := s.store.lookup(h.Pub)
	if !known {
		if !s.newID.allow(c.src) {
			return fail(proto.ErrRate)
		}
		var err error
		if id, err = s.store.assign(h.Pub); err != nil {
			s.logf("assign ID: %v", err)
			return fail(proto.ErrBad)
		}
	}
	c.id, c.role = id, h.Role
	wel = proto.Msg{Type: proto.TWelcome, ID: id}
	if s.turn != nil {
		wel.ICE = s.turn.stun()
	}
	return wel, true
}

func (c *conn) send(m proto.Msg) {
	select {
	case c.out <- m:
	default:
		c.stop() // peer is not reading; dropping it is safer than blocking others
	}
}

func (c *conn) writeLoop(ctx context.Context) {
	defer c.stop()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	timed := func(f func(context.Context) error) error {
		tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return f(tctx)
	}
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case m := <-c.out:
			err = timed(func(t context.Context) error { return wsjson.Write(t, c.ws, m) })
		case <-ping.C:
			err = timed(c.ws.Ping)
		}
		if err != nil {
			return
		}
	}
}

func (s *Server) drop(c *conn) {
	s.mu.Lock()
	if s.hosts[c.id] == c {
		delete(s.hosts, c.id)
		s.logf("host %s offline", c.id)
	}
	delete(s.phones, c)
	delete(s.rings, c.ring)
	var gone []*session
	for _, ss := range s.sessions {
		if ss.viewer == c || ss.host == c {
			gone = append(gone, ss)
		}
	}
	s.mu.Unlock()
	for _, ss := range gone {
		s.endSession(ss, c)
	}
}

func (s *Server) endSession(ss *session, by *conn) {
	s.mu.Lock()
	if s.sessions[ss.sid] != ss {
		s.mu.Unlock()
		return
	}
	delete(s.sessions, ss.sid)
	users := ss.turnUsers
	s.mu.Unlock()
	if s.turn != nil {
		s.turn.expire(users)
	}
	for _, p := range []*conn{ss.viewer, ss.host} {
		if p != by {
			p.send(proto.Msg{Type: proto.TClose, SID: ss.sid})
		}
	}
}

func (s *Server) handle(c *conn, m proto.Msg) {
	switch m.Type {
	case proto.TConnect:
		s.handleConnect(c, m)
		return
	case proto.TWake:
		s.handleWake(c, m)
		return
	case proto.TWoke:
		s.mu.Lock()
		v := s.rings[m.SID]
		s.mu.Unlock()
		if v != nil && c.role == rolePhone {
			v.send(proto.Msg{Type: proto.TWoke, Err: m.Err})
		}
		return
	}
	s.mu.Lock()
	ss := s.sessions[m.SID]
	s.mu.Unlock()
	if ss == nil || (ss.viewer != c && ss.host != c) {
		return
	}
	switch m.Type {
	case proto.TRelay:
		peer := ss.host
		if c == ss.host {
			peer = ss.viewer
		}
		peer.send(proto.Msg{Type: proto.TRelay, SID: ss.sid, Data: m.Data})
	case proto.TClose:
		s.endSession(ss, c)
	case proto.TTurn:
		// Only the host may ask, and it does so after checking the password.
		if c != ss.host {
			return
		}
		rep := proto.Msg{Type: proto.TTurn, SID: ss.sid}
		if s.turn != nil {
			ice, user := s.turn.issue()
			s.mu.Lock()
			ss.turnUsers = append(ss.turnUsers, user)
			s.mu.Unlock()
			rep.ICE = ice
		}
		c.send(rep)
	}
}

func (s *Server) handleConnect(c *conn, m proto.Msg) {
	fail := func(code string) { c.send(proto.Msg{Type: proto.TError, Err: code, Target: m.Target}) }
	if c.role != proto.RoleViewer {
		fail(proto.ErrBad)
		return
	}
	if !s.connect.allow(c.src) {
		fail(proto.ErrRate)
		return
	}
	id, err := proto.ParseID(m.Target)
	if err != nil {
		fail(proto.ErrBad)
		return
	}
	s.mu.Lock()
	h := s.hosts[id]
	var ss *session
	if h != nil {
		ss = &session{sid: token(), viewer: c, host: h}
		s.sessions[ss.sid] = ss
	}
	s.mu.Unlock()
	if h == nil {
		fail(proto.ErrOffline)
		return
	}
	c.send(proto.Msg{Type: proto.TConnected, SID: ss.sid, Target: id})
	h.send(proto.Msg{Type: proto.TIncoming, SID: ss.sid, From: c.id, Src: c.src})
}

// watch makes c a phone. It returns what is wrong, if anything.
func (s *Server) watch(c *conn, m proto.Msg) string {
	topics := proto.ParseTopics(m.Topics)
	if topics == nil {
		return proto.ErrBad
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for p := range s.phones {
		if p.src == c.src {
			n++
		}
	}
	if n >= maxPhones {
		return proto.ErrRate
	}
	c.role, c.topics = rolePhone, topics
	s.phones[c] = true
	return ""
}

// handleWake passes a call on to the phones that wait for it. Whether it is
// genuine only they can tell.
func (s *Server) handleWake(c *conn, m proto.Msg) {
	fail := func(code string) { c.send(proto.Msg{Type: proto.TError, Err: code}) }
	switch {
	case c.role != proto.RoleViewer || !proto.ValidTopic(m.Topic) || len(m.Data) > 256:
		fail(proto.ErrBad)
		return
	case !s.connect.allow(c.src):
		fail(proto.ErrRate)
		return
	}
	sid := token()
	s.mu.Lock()
	var to []*conn
	for p := range s.phones {
		if slices.Contains(p.topics, m.Topic) {
			to = append(to, p)
		}
	}
	if len(to) > 0 {
		delete(s.rings, c.ring)
		c.ring = sid
		s.rings[sid] = c
	}
	s.mu.Unlock()
	if len(to) == 0 {
		fail(proto.ErrNoPhone)
		return
	}
	c.send(proto.Msg{Type: proto.TRinging})
	for _, p := range to {
		p.send(proto.Msg{Type: proto.TWake, SID: sid, Topic: m.Topic, Data: m.Data})
	}
}
