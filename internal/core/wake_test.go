package core

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/server"
	"vview/internal/session"
	"vview/internal/wake"
)

func TestCallPhone(t *testing.T) {
	phoneWait = 300 * time.Millisecond
	defer func() { phoneWait = 10 * time.Second }()
	srv, err := server.New(server.Options{Quiet: true})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv.Handler())
	defer func() { srv.Close(); hs.Close() }()
	url := strings.Replace(hs.URL, "http", "ws", 1) + "/ws"
	_, key, _ := ed25519.GenerateKey(nil)
	k, ctx := wake.NewKey(), context.Background()
	call := func(want error) {
		t.Helper()
		if err := callPhone(ctx, url, key, k); !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
	call(errNoPhone)
	answers := make(chan string, 1)
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	wsjson.Write(ctx, ws, proto.Msg{Type: proto.TWatch, Topics: wake.Topic(k)})
	go func() {
		for {
			var m proto.Msg
			if wsjson.Read(ctx, ws, &m) != nil {
				return
			}
			if !wake.Check(k, m.Data, time.Now()) {
				t.Error("the call is not genuine")
			}
			if a := <-answers; a != "none" {
				wsjson.Write(ctx, ws, proto.Msg{Type: proto.TWoke, SID: m.SID, Err: a})
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)
	for a, want := range map[string]error{"": nil, "clock": errPhoneClock, "net": errPhoneNet, "none": errPhoneMute} {
		answers <- a
		call(want)
	}
}

// The whole way: the other machine is offline, the button is offered, the phone
// is called, the machine comes online and the session starts by itself.
func TestWakingUp(t *testing.T) {
	srv, err := server.New(server.Options{Quiet: true})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv.Handler())
	defer func() { srv.Close(); hs.Close() }()
	url := strings.Replace(hs.URL, "http", "ws", 1) + "/ws"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, hostKey, _ := ed25519.GenerateKey(nil)
	_, key, _ := ed25519.GenerateKey(nil)
	k := wake.NewKey()
	host := session.NewHost(session.HostOptions{Password: func() string { return "abc23456" }, Input: nobody{},
		Wake:      func() string { return k },
		NewScreen: func() (screen.Source, error) { return screen.NewFake(screen.Monitor{W: 64, H: 48, Primary: true}), nil }})
	online := func() *relay.Client {
		c, err := relay.Dial(ctx, url, hostKey, proto.RoleHost)
		if err != nil {
			t.Error(err)
			return nil
		}
		go host.Serve(ctx, c)
		return c
	}
	c := online()
	id := c.ID
	c.Close()

	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	wsjson.Write(ctx, ws, proto.Msg{Type: proto.TWatch, Topics: wake.Topic(k)})
	go func() {
		var m proto.Msg
		if wsjson.Read(ctx, ws, &m) == nil {
			wsjson.Write(ctx, ws, proto.Msg{Type: proto.TWoke, SID: m.SID})
			time.Sleep(time.Second)
			online()
		}
	}()

	v := &viewer{viewerInit: viewerInit{Server: url, Target: id, Password: "abc23456", Dir: t.TempDir(), Key: key, Wake: k},
		ctx: ctx, retry: make(chan string, 1), ring: make(chan struct{}, 1), back: make(chan struct{}, 1), files: map[int64]string{}}
	until := func(what string, limit time.Duration, f func(pageState) bool) {
		t.Helper()
		var st pageState
		for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			v.mu.Lock()
			st = v.state
			v.mu.Unlock()
			if f(st) {
				return
			}
		}
		t.Fatalf("not %s: %+v", what, st)
	}
	go v.drive()
	until("offered", 5*time.Second, func(s pageState) bool { return s.S == "error" && s.Wake })
	v.wakeUp()
	until("waiting", 5*time.Second, func(s pageState) bool { return s.S == "waking" && s.Msg == wakingText })
	until("live", 20*time.Second, func(s pageState) bool { return s.S == "live" })
	host.Disconnect()
	until("ended", 5*time.Second, func(s pageState) bool { return s.S == "ended" && !s.Wake })
}

type nobody struct{}

func (nobody) Apply(input.Event, screen.Monitor) error { return nil }

func TestVigil(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var g vigil
	tick := func(after time.Duration, inUse, working, stay, woke bool) {
		t.Helper()
		now = now.Add(after)
		if s, w := g.tick(now, inUse, working); s != stay || w != woke {
			t.Errorf("stay %v woke %v", s, w)
		}
	}
	tick(0, false, false, false, false)
	tick(awakeTick, false, false, false, false)
	tick(3*time.Hour, false, false, true, true) // slept, and was woken
	for range 30 {
		tick(awakeTick, false, false, true, false)
	}
	tick(awakeTick, true, false, true, false) // someone is in control
	for range 119 {
		tick(awakeTick, false, false, true, false)
	}
	tick(awakeTick, false, false, false, false)
	tick(awakeTick, false, true, true, false) // a job
	tick(awakeTick, false, false, false, false)
}
