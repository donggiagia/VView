// Package relay talks to the rendezvous server.
package relay

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"vview/internal/proto"
)

// Client is one authenticated connection.
type Client struct {
	ID  string
	ICE []proto.ICE
	// What the server says about signing in, to a viewer.
	Methods []string
	Need    bool
	Email   string
	// Trace, when set right after Dial, sees every message sent. For tests.
	Trace func(proto.Msg)

	ws   *websocket.Conn
	in   chan proto.Msg
	ctx  context.Context
	stop context.CancelFunc
	once sync.Once
	why  error
}

// ServerURL turns what the user typed into a WebSocket URL. A bare domain name
// such as "vview.example.workers.dev" is reached over TLS; "1.2.3.4" and
// anything with a port of its own is taken for a server on the local network.
func ServerURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("Chưa có địa chỉ máy chủ")
	}
	if !strings.Contains(s, "://") {
		scheme := "ws://"
		if host, _, _ := strings.Cut(s, "/"); strings.Contains(host, ".") && !strings.Contains(host, ":") && net.ParseIP(host) == nil {
			scheme = "wss://"
		}
		s = scheme + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", errors.New("Địa chỉ máy chủ không hợp lệ")
	}
	switch u.Scheme {
	case "ws", "wss":
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", errors.New("Địa chỉ máy chủ không hợp lệ")
	}
	if u.Scheme == "ws" && u.Port() == "" {
		u.Host += ":8750"
	}
	u.Path, u.RawQuery, u.Fragment = "/ws", "", ""
	return u.String(), nil
}

// serverName is the host as the server sees it in a request.
func serverName(addr string) string {
	u, err := url.Parse(addr)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "wss" {
		return strings.TrimSuffix(host, ":443")
	}
	return strings.TrimSuffix(host, ":80")
}

// Dial connects and signs in with the device key.
func Dial(ctx context.Context, server string, key ed25519.PrivateKey, role string) (*Client, error) {
	addr, err := ServerURL(server)
	if err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(dctx, addr, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(proto.MaxMessage)
	ok := false
	defer func() {
		if !ok {
			ws.CloseNow()
		}
	}()
	step := func(out proto.Msg, want string) (in proto.Msg, err error) {
		if err = wsjson.Write(dctx, ws, out); err != nil {
			return
		}
		if err = wsjson.Read(dctx, ws, &in); err != nil {
			return
		}
		if in.Type != want {
			err = fmt.Errorf("server refused: %s", in.Err)
		}
		return
	}
	ch, err := step(proto.Msg{Type: proto.THello, Role: role, Pub: key.Public().(ed25519.PublicKey)}, proto.TChallenge)
	if err != nil {
		return nil, err
	}
	wel, err := step(proto.Msg{Type: proto.TAuth, Sig: proto.SignAuth(key, ch.Nonce, role),
		Sig2: proto.SignAuthFor(key, ch.Nonce, role, serverName(addr))}, proto.TWelcome)
	if err != nil {
		return nil, err
	}
	ok = true
	c := &Client{ID: wel.ID, ICE: wel.ICE, Methods: wel.Methods, Need: wel.Need, Email: proto.CleanEmail(wel.Email), ws: ws, in: make(chan proto.Msg, 64)}
	c.ctx, c.stop = context.WithCancel(context.Background())
	go c.read()
	go c.ping()
	return c, nil
}

func (c *Client) read() {
	defer close(c.in)
	defer c.Close()
	for {
		var m proto.Msg
		if err := wsjson.Read(c.ctx, c.ws, &m); err != nil {
			c.end(err)
			return
		}
		select {
		case c.in <- m:
		case <-c.ctx.Done():
			return
		}
	}
}

// A machine whose link has died cannot be reached until it notices.
const (
	pingEvery = 12 * time.Second
	pingWait  = 8 * time.Second
)

func (c *Client) ping() {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(c.ctx, pingWait)
			err := c.ws.Ping(ctx)
			cancel()
			if err != nil {
				c.end(fmt.Errorf("no answer to a ping: %w", err))
				return
			}
		}
	}
}

// Recv yields incoming messages and is closed when the connection ends.
func (c *Client) Recv() <-chan proto.Msg { return c.in }

// Send delivers one message.
func (c *Client) Send(m proto.Msg) error {
	if c.Trace != nil {
		c.Trace(m)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c.ws, m)
}

func (c *Client) end(why error) {
	c.once.Do(func() { c.why = why })
	c.stop()
	c.ws.CloseNow()
}

// Close ends the connection.
func (c *Client) Close() { c.end(errors.New("closed here")) }

// Why is what ended the connection. Ask only once Recv is closed.
func (c *Client) Why() error {
	c.once.Do(func() {})
	return c.why
}

// Probe says how long it takes to reach a server, without signing in.
func Probe(ctx context.Context, server string) (time.Duration, error) {
	addr, err := ServerURL(server)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	began := time.Now()
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		return 0, err
	}
	took := time.Since(began)
	ws.CloseNow()
	return took, nil
}
