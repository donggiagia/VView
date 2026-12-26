package main

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/secret"
	"vview/internal/session"
)

// secure controls the VView using dir on a machine that has the service, and
// goes where only the service can: the Ctrl+Alt+Del screen, and with lock the
// lock screen. Pictures are kept of those two, never of the user's desktop.
// Nobody but the user can unlock the machine again.
func secure(server, dir, shots string, lock bool) {
	st, err := secret.Open(dir)
	check(err)
	pw, _ := st.Password()
	_, key, _ := ed25519.GenerateKey(nil)
	ctx := context.Background()
	var mu sync.Mutex
	var img *image.RGBA
	var frames int
	caps := ""
	up := make(chan struct{})
	var b *session.Both
	b, err = session.ConnectBoth(ctx, func(ctx context.Context) (*relay.Client, error) {
		return relay.Dial(ctx, server, key, proto.RoleViewer)
	}, st.ID(), pw, session.ViewerOptions{
		OnCtl: func(c session.Ctl) {
			switch c.T {
			case session.CCaps:
				mu.Lock()
				caps = c.S
				mu.Unlock()
				fmt.Println("caps:", c.S)
			case session.CBlocked:
				fmt.Println("blocked:", c.I)
			case session.CSAS, session.CRefused:
				fmt.Println(c.T, c.S)
			}
		},
		OnFrame: func(d []byte) {
			<-up
			f, err := screen.ParseFrame(d)
			if err != nil {
				fmt.Println("BAD  frame", err)
				return
			}
			mu.Lock()
			if img == nil || img.Rect.Dx() != f.W || img.Rect.Dy() != f.H {
				img = image.NewRGBA(image.Rect(0, 0, f.W, f.H))
			}
			screen.Apply(img, f)
			frames++
			mu.Unlock()
			go b.Send(session.Ctl{T: session.CAck, N: f.Seq})
		}})
	check(err)
	close(up)
	defer b.Close()

	// small is the picture as a coarse grid, enough to tell screens apart.
	small := func() (g [32 * 18]int) {
		mu.Lock()
		defer mu.Unlock()
		if img == nil {
			return
		}
		for i := range g {
			x, y := (i%32*2+1)*img.Rect.Dx()/64, (i/32*2+1)*img.Rect.Dy()/36
			c := img.RGBAAt(x, y)
			g[i] = int(c.R) + int(c.G) + int(c.B)
		}
		return
	}
	differs := func(a, b [32 * 18]int) int {
		n := 0
		for i := range a {
			if d := a[i] - b[i]; d > 40 || d < -40 {
				n++
			}
		}
		return n * 100 / len(a)
	}
	save := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		f, err := os.Create(filepath.Join(shots, name+".png"))
		check(err)
		png.Encode(f, img)
		f.Close()
	}
	press := func(code string) {
		for _, down := range []bool{true, false} {
			b.Send(session.Ctl{T: session.CInput, E: &input.Event{T: input.Key, Code: code, Down: down}})
			time.Sleep(60 * time.Millisecond)
		}
	}
	result := func(name string, ok bool, extra ...any) {
		word := "ok  "
		if !ok {
			word = "BAD "
		}
		fmt.Println(append([]any{word, name}, extra...)...)
	}

	has := false
	for end := time.Now().Add(20 * time.Second); !has && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		mu.Lock()
		has = strings.Contains(caps, "sas")
		mu.Unlock()
	}
	result("service in front", has)
	if !has {
		return
	}
	time.Sleep(2 * time.Second)
	desk := small()
	result("desktop seen through the service", frames > 0, frames, "pictures")

	// until waits for the picture to be, or no longer be, the desktop.
	until := func(away bool) (bool, time.Duration) {
		begin := time.Now()
		for time.Since(begin) < 5*time.Second {
			if differs(desk, small()) > 30 == away {
				return true, time.Since(begin).Round(10 * time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond)
		}
		return false, 5 * time.Second
	}
	for i := 1; i <= 6; i++ {
		b.Send(session.Ctl{T: session.CSAS})
		ok, took := until(true)
		result(fmt.Sprintf("%d. Ctrl+Alt+Del screen", i), ok, took)
		if !ok {
			continue
		}
		time.Sleep(time.Second)
		if d := differs(desk, small()); d <= 30 {
			result("it stayed", false, "someone at the machine closed it?")
			continue
		}
		save("sas")
		press("Escape")
		ok, took = until(false)
		result("   Esc closed it", ok, took)
		time.Sleep(700 * time.Millisecond)
	}
	if !lock {
		return
	}
	check(exec.Command("rundll32.exe", "user32.dll,LockWorkStation").Run())
	time.Sleep(4 * time.Second)
	locked := small()
	d := differs(desk, locked)
	result("lock screen", d > 30, d, "% changed")
	if d > 30 {
		save("lock")
		press("Space")
		time.Sleep(2500 * time.Millisecond)
		d = differs(locked, small())
		result("a key reached the lock screen", d > 5, d, "% changed")
		save("lock-key")
	}
}
