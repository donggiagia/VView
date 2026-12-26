package server

import (
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/pion/logging"
	"github.com/pion/turn/v5"

	"vview/internal/proto"
)

const (
	turnRealm = "vview"
	// turnTTL bounds a credential's life while its session is open.
	turnTTL = 12 * time.Hour
	// turnGrace keeps a relayed session alive briefly after signalling drops.
	turnGrace = 10 * time.Minute
)

type turnServer struct {
	srv    *turn.Server
	public string
	port   string

	mu    sync.Mutex
	users map[string]turnUser
}

type turnUser struct {
	key     []byte
	expires time.Time
}

func startTurn(opt Options) (*turnServer, error) {
	ip := net.ParseIP(opt.PublicIP)
	if ip == nil {
		return nil, fmt.Errorf("invalid public IP %q", opt.PublicIP)
	}
	udp, err := net.ListenPacket("udp4", opt.TurnAddr)
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(udp.LocalAddr().String())
	host, _, _ := net.SplitHostPort(opt.TurnAddr)
	tcp, err := net.Listen("tcp4", net.JoinHostPort(host, port))
	if err != nil {
		udp.Close()
		return nil, err
	}
	t := &turnServer{public: opt.PublicIP, port: port, users: map[string]turnUser{}}
	gen := &turn.RelayAddressGeneratorPortRange{
		RelayAddress: ip, Address: "0.0.0.0", MinPort: 50000, MaxPort: 50999, MaxRetries: 50,
	}
	// Without this filter the relay could be used to reach services on the
	// server's own private network.
	permit := func(_ net.Addr, peer net.IP) bool {
		if opt.AllowPrivatePeers {
			return true
		}
		return peer.Equal(ip) || !(peer.IsPrivate() || peer.IsLoopback() || peer.IsLinkLocalUnicast() ||
			peer.IsUnspecified() || peer.IsMulticast())
	}
	t.srv, err = turn.NewServer(turn.ServerConfig{
		Realm:         turnRealm,
		AuthHandler:   t.auth,
		LoggerFactory: logging.NewDefaultLoggerFactory(),
		PacketConnConfigs: []turn.PacketConnConfig{
			{PacketConn: udp, RelayAddressGenerator: gen, PermissionHandler: permit},
		},
		ListenerConfigs: []turn.ListenerConfig{
			{Listener: tcp, RelayAddressGenerator: gen, PermissionHandler: permit},
		},
	})
	if err != nil {
		udp.Close()
		tcp.Close()
		return nil, err
	}
	return t, nil
}

func (t *turnServer) auth(ra *turn.RequestAttributes) (string, []byte, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	u, ok := t.users[ra.Username]
	if !ok || time.Now().After(u.expires) {
		return "", nil, false
	}
	return ra.Username, u.key, true
}

func (t *turnServer) addr() string { return net.JoinHostPort(t.public, t.port) }

func (t *turnServer) stun() []proto.ICE {
	return []proto.ICE{{URLs: []string{"stun:" + t.addr()}}}
}

func (t *turnServer) issue() ([]proto.ICE, string) {
	user, pass := token(), token()
	t.mu.Lock()
	t.users[user] = turnUser{turn.GenerateAuthKey(user, turnRealm, pass), time.Now().Add(turnTTL)}
	t.mu.Unlock()
	return append(t.stun(), proto.ICE{
		URLs: []string{"turn:" + t.addr() + "?transport=udp", "turn:" + t.addr() + "?transport=tcp"},
		User: user, Pass: pass,
	}), user
}

func (t *turnServer) expire(users []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	end := time.Now().Add(turnGrace)
	for _, n := range users {
		if u, ok := t.users[n]; ok && u.expires.After(end) {
			u.expires = end
			t.users[n] = u
		}
	}
}

func (t *turnServer) sweep() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for n, u := range t.users {
		if time.Now().After(u.expires) {
			delete(t.users, n)
		}
	}
}

func (t *turnServer) close() { t.srv.Close() }
