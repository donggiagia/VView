package session

import (
	"context"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"

	"github.com/pion/webrtc/v4"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
)

func TestServiceInFront(t *testing.T) {
	r := newRig(t)
	red, blue := color.RGBA{200, 0, 0, 255}, color.RGBA{0, 0, 200, 255}
	r.screen.Fill(image.Rect(0, 0, 640, 480), red)

	// The service: another ID, another screen, and only for our viewer.
	k := key()
	secure := screen.NewFake(screen.Monitor{W: 800, H: 600, Primary: true})
	secure.Fill(image.Rect(0, 0, 800, 600), blue)
	hands, sas := &sink{}, make(chan bool, 1)
	allowed := ""
	h := NewHost(HostOptions{Password: func() string { return pass }, Input: hands, ScreenOnly: true,
		Allow: func(id string) bool { return id == allowed }, SAS: func() error { sas <- true; return ErrNoPath },
		NewScreen: func() (screen.Source, error) { return secure, nil }})
	hc, err := relay.Dial(context.Background(), r.url, key(), proto.RoleHost)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go h.Serve(ctx, hc)
	t.Cleanup(func() { h.Disconnect(); cancel(); hc.Close() })

	dial := func(ctx context.Context) (*relay.Client, error) { return relay.Dial(ctx, r.url, k, proto.RoleViewer) }
	c, err := dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Connect(ctx, c, hc.ID, pass, ViewerOptions{}); err != ErrLost {
		t.Fatalf("service open to anyone: %v", err)
	}
	c.Close()
	allowed = c.ID

	var mu sync.Mutex
	var img *image.RGBA
	var ctls []Ctl
	up := make(chan struct{})
	var b *Both
	b, err = ConnectBoth(ctx, dial, r.id, pass, ViewerOptions{
		OnCtl: func(c Ctl) { mu.Lock(); ctls = append(ctls, c); mu.Unlock() },
		OnFrame: func(d []byte) {
			<-up
			f, err := screen.ParseFrame(d)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			if img == nil || img.Rect.Dx() != f.W || img.Rect.Dy() != f.H {
				img = image.NewRGBA(image.Rect(0, 0, f.W, f.H))
			}
			screen.Apply(img, f)
			mu.Unlock()
			go b.Send(Ctl{T: CAck, N: f.Seq})
		}})
	if err != nil {
		t.Fatal(err)
	}
	close(up)
	shows := func(w int, want color.RGBA) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			if img == nil || img.Rect.Dx() != w {
				return false
			}
			g := img.RGBAAt(w-5, 5)
			return max(g.R, want.R)-min(g.R, want.R) < 12 && max(g.B, want.B)-min(g.B, want.B) < 12
		}
	}
	last := func(typ string) string {
		mu.Lock()
		defer mu.Unlock()
		for i := len(ctls) - 1; i >= 0; i-- {
			if ctls[i].T == typ {
				return ctls[i].S
			}
		}
		return ""
	}
	wait(t, "main screen", shows(640, red))

	r.host.SetSecure(hc.ID)
	wait(t, "secure screen", shows(800, blue))
	if s := last(CCaps); !strings.Contains(s, "sas") || !strings.Contains(s, "chat") || strings.Contains(s, CapSecure) {
		t.Errorf("caps %q", s)
	}
	b.Send(Ctl{T: CInput, E: &input.Event{T: input.Key, Code: "KeyA", Down: true}})
	wait(t, "input at the service", func() bool { e, _ := hands.last(); return e.Code == "KeyA" })
	if _, n := r.sink.last(); n != 0 {
		t.Error("input went to the main session as well")
	}
	b.Send(Ctl{T: CSAS})
	<-sas
	wait(t, "SAS trouble reported", func() bool { return last(CSAS) == ErrNoPath.Error() })
	if err := b.Chat("vẫn chat được"); err != nil {
		t.Error(err)
	}
	wait(t, "chat", func() bool { return r.items.last().Text == "vẫn chat được" })

	// The service goes away, comes back, and goes with the main session.
	r.screen.Fill(image.Rect(0, 0, 640, 480), color.RGBA{200, 0, 90, 255})
	r.host.SetSecure("")
	h.Disconnect()
	wait(t, "main screen again", shows(640, color.RGBA{200, 0, 90, 255}))
	if s := last(CCaps); strings.Contains(s, "sas") {
		t.Errorf("caps %q", s)
	}
	r.host.SetSecure(hc.ID)
	wait(t, "secure screen again", shows(800, blue))
	b.Close()
	wait(t, "both over", func() bool { return h.Active() == "" && r.host.Active() == "" })
}

// A service must not take files, sound or chat from anyone.
func TestScreenOnlyRefusesTheRest(t *testing.T) {
	r := newRig(t)
	r.host.opt.ScreenOnly = true
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Chat("có ai không"); err != nil {
		t.Fatal(err)
	}
	go v.SendFile(context.Background(), "a.exe", 3, strings.NewReader("abc"))
	wait(t, "file channel closed", func() bool {
		v.talk.mu.Lock()
		defer v.talk.mu.Unlock()
		return v.talk.dc != nil && v.talk.dc.ReadyState() == webrtc.DataChannelStateClosed
	})
	wait(t, "caps", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		for _, c := range v.ctls {
			if c.T == CCaps {
				return c.S == "screen reboot"
			}
		}
		return false
	})
	if it := r.items.last(); it.ID != 0 {
		t.Errorf("host took %+v", it)
	}
}
