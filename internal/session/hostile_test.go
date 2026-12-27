package session

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
)

// FuzzControl feeds a host whatever a viewer might send.
func FuzzControl(f *testing.F) {
	for _, s := range []string{`{"t":"in","e":{"t":"k","c":"KeyA","d":true}}`, `{"t":"mon","i":-5}`, `{"t":"clip","s":"x"}`,
		`{"t":"chat","s":"x"}`, `{"t":"ack","n":9}`, `{"t":"in","e":{"t":"m","x":1e999}}`, `{"t":"in"}`, `null`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		s := &hostSession{h: &Host{}, sel: make(chan int, 4), acks: make(chan uint32, 16), keys: input.NewTracker(&sink{})}
		s.ctx, s.cancel = context.WithCancel(context.Background())
		defer s.cancel()
		s.mon.Store(&screen.Monitor{W: 100, H: 100})
		s.talk = newTalk(s.ctx, func(Ctl) error { return nil }, nil, nil)
		var c Ctl
		if json.Unmarshal(b, &c) == nil && c.T == CBye {
			return // needs a connection to close
		}
		s.control(b)
	})
}

// FuzzFiles feeds the receiving side of a file transfer.
func FuzzFiles(f *testing.F) {
	f.Add([]byte("\x00"+`{"t":"offer","n":1,"name":"..\\..\\a.exe","size":3}`), []byte("\x01\x00\x00\x00\x01abc"), []byte("\x00"+`{"t":"end","n":1}`))
	f.Add([]byte("\x00"+`{"t":"offer","n":1,"size":-1}`), []byte("\x01\x00"), []byte("\x00"+`{"t":"stop","n":1}`))
	f.Fuzz(func(t *testing.T, a, b, c []byte) {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		k := newTalk(ctx, func(Ctl) error { return nil }, nil, nil)
		k.rest = &Answer{Path: filepath.Join(dir, "agreed to")} // answers at once
		for _, m := range [][]byte{a, b, c} {
			k.receive(m)
		}
		k.inMu.Lock()
		k.drop(FileStopped, errStopped)
		k.inMu.Unlock()
	})
}

// FuzzPipe joins chunks of any shape.
func FuzzPipe(f *testing.F) {
	f.Add([]byte("\x00ab"), []byte("\x01c"))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		p := &pipe{max: 1 << 10}
		for _, c := range [][]byte{a, b, a, b} {
			if m, err := p.add(c); err != nil && m != nil {
				t.Fatal("message with an error")
			}
			if len(p.buf) > p.max {
				t.Fatal("grew past the limit")
			}
		}
	})
}

// Callers who connect and then say nothing leave room for others.
func TestSilentCallers(t *testing.T) {
	r := newRig(t)
	var idle []*relay.Client
	refused := 0
	for range 2 {
		c, err := relay.Dial(context.Background(), r.url, key(), proto.RoleViewer)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		idle = append(idle, c)
		for range 6 {
			c.Send(proto.Msg{Type: proto.TConnect, Target: r.id})
			if m := <-c.Recv(); m.Type == proto.TClose {
				refused++ // of an earlier call
			}
		}
	}
	for _, c := range idle {
		for drained := false; !drained; {
			select {
			case m := <-c.Recv():
				if m.Type == proto.TClose {
					refused++
				}
			case <-time.After(700 * time.Millisecond):
				drained = true
			}
		}
	}
	if refused != 4 { // all come from one address, which may hold eight places
		t.Fatalf("%d of 12 refused", refused)
	}
}
