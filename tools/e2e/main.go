// Command e2e exercises a running VView from outside.
//
//	e2e info  DIR                    print the ID and whether a password is set
//	e2e host  SERVER PASSWORD        share a synthetic, moving screen
//	e2e scroll SERVER PASSWORD       share a full-screen scroll and print pictures per second
//	e2e viewer SERVER ID PASSWORD EXE  open EXE's viewer window directly
//	e2e probe SERVER DIR SECONDS     control the VView using DIR and measure pictures
//	e2e pull  SERVER ID PASSWORD SECONDS  the same for any machine
//	e2e talk  SERVER DIR FILES       control the VView using DIR, chat and swap files
//	e2e secure SERVER DIR SHOTS [lock]  go to the Ctrl+Alt+Del and lock screens of the VView using DIR
//	e2e use   SERVER DIR SHOT SECONDS  work with the desktop of the VView using DIR
//	e2e desk  NAME run EXE ARGS      run EXE on a hidden desktop, out of the user's way
//	e2e desk  NAME list              list the windows there
//	e2e desk  NAME minimize TITLE    minimize one
//	e2e desk  NAME close TITLE       press its X
//	e2e desk  NAME yes|no            answer a message box
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"vview/internal/audio"
	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/secret"
	"vview/internal/session"
)

func check(err error) {
	if err != nil {
		fmt.Println("ERROR:", err)
		os.Exit(1)
	}
}

type printer struct{}

func (printer) Apply(e input.Event, _ screen.Monitor) error {
	if e.T != input.Move {
		fmt.Printf("input %+v\n", e)
	}
	return nil
}

// scroller moves a tall page of text-like marks, and takes as long per
// picture as a real capture does.
type scroller struct {
	*screen.Fake
	page *image.RGBA
	y    int
	n    atomic.Int64
}

func newScroller() *scroller {
	s := &scroller{Fake: screen.NewFake(screen.Monitor{W: 1440, H: 900, Primary: true}), page: image.NewRGBA(image.Rect(0, 0, 1440, 5000))}
	draw.Draw(s.page, s.page.Rect, image.White, image.Point{}, draw.Src)
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 90000; i++ {
		x, y := rng.Intn(1430), rng.Intn(312)*16+3
		draw.Draw(s.page, image.Rect(x, y+rng.Intn(5), x+1+rng.Intn(5), y+5+rng.Intn(5)), image.Black, image.Point{}, draw.Src)
	}
	return s
}

func (s *scroller) Grab() (*image.RGBA, error) {
	time.Sleep(20 * time.Millisecond)
	s.n.Add(1)
	s.y = (s.y + 40) % 4000
	img := *s.page.SubImage(image.Rect(0, s.y, 1440, s.y+900)).(*image.RGBA)
	img.Rect = image.Rect(0, 0, 1440, 900)
	return &img, nil
}

// tone is a sound too soft to notice.
func tone(ctx context.Context, out func([]int16)) error {
	pcm := make([]int16, audio.PacketFrames*audio.Channels)
	tick := time.NewTicker(time.Second / 50)
	defer tick.Stop()
	for n := 0; ; {
		for i := 0; i < len(pcm); i += 2 {
			pcm[i] = int16(80 * math.Sin(2*math.Pi*500*float64(n)/audio.Rate))
			pcm[i+1] = pcm[i]
			n++
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			out(pcm)
		}
	}
}

// into takes every file, putting it in a folder.
func into(dir string) func(context.Context, session.Item) session.Answer {
	return func(_ context.Context, it session.Item) session.Answer {
		return session.Answer{Path: filepath.Join(dir, it.Name)}
	}
}

func main() {
	a := os.Args[1:]
	_, key, _ := ed25519.GenerateKey(nil)
	if s := os.Getenv("E2E_KEY"); s != "" { // the same machine each time
		sum := sha256.Sum256([]byte(s))
		key = ed25519.NewKeyFromSeed(sum[:])
	}
	ctx := context.Background()
	switch a[0] {
	case "info":
		st, err := secret.Open(a[1])
		check(err)
		pw, def := st.Password()
		// A fingerprint shows whether the password changed without printing it.
		fmt.Printf("id=%s default=%v pwhash=%x\n", st.ID(), def, sha256.Sum256([]byte(pw)))
	case "host":
		heard := make(chan session.Item, 1000)
		scr := screen.NewFake(screen.Monitor{W: 1440, H: 900, Primary: true}, screen.Monitor{X: 1440, W: 1024, H: 768})
		var h *session.Host
		dir, err := os.MkdirTemp("", "vview-e2e") // not the real Downloads
		check(err)
		who := func() string { return h.Who() }
		h = session.NewHost(session.HostOptions{Password: func() string { return a[2] }, Input: printer{},
			NewScreen: func() (screen.Source, error) { return scr, nil }, OnChange: func(id string) { fmt.Println("control:", id, who()) },
			Audio: tone, Save: into(dir), OnItem: func(it session.Item) { fmt.Printf("item %+v\n", it); heard <- it },
			Restart: func(force bool) error { fmt.Println("restart, force:", force); return nil }})
		go func() {
			for it := range heard { // answer the way a person would
				if it.Text == "ping" && !it.Mine {
					h.Chat("pong")
					h.SendFile(ctx, "từ máy kia.txt", 5, strings.NewReader("hello"))
				}
			}
		}()
		go func() {
			for i := 0; ; i++ {
				x := i * 8 % 1200
				if n, _ := scr.Current(); n == 0 {
					scr.Fill(image.Rect(0, 400, 1440, 480), color.RGBA{240, 244, 246, 255})
					scr.Fill(image.Rect(x, 400, x+120, 480), color.RGBA{180, 26, 26, 255})
				}
				time.Sleep(50 * time.Millisecond)
			}
		}()
		c, err := relay.Dial(ctx, a[1], key, proto.RoleHost)
		check(err)
		fmt.Println(c.ID)
		h.Serve(ctx, c)
	case "scroll":
		scr := newScroller()
		h := session.NewHost(session.HostOptions{Password: func() string { return a[2] }, Input: printer{},
			NewScreen: func() (screen.Source, error) { return scr, nil }})
		c, err := relay.Dial(ctx, a[1], key, proto.RoleHost)
		check(err)
		fmt.Println(c.ID)
		go func() {
			for last := int64(0); ; time.Sleep(time.Second) {
				if n := scr.n.Load(); n != last {
					fmt.Println("pictures/s:", n-last)
					last = n
				}
			}
		}()
		h.Serve(ctx, c)
	case "viewer":
		b, _ := json.Marshal(map[string]any{"Server": a[1], "Target": a[2], "Password": a[3], "Key": key, "Dir": filepath.Join(filepath.Dir(a[4]), "V")})
		cmd := exec.Command(a[4], "--role=viewer")
		in, err := cmd.StdinPipe()
		check(err)
		cmd.Stderr = os.Stderr
		check(cmd.Start())
		fmt.Println(cmd.Process.Pid)
		in.Write(append(b, '\n'))
		cmd.Wait()
	case "talk":
		st, err := secret.Open(a[2])
		check(err)
		pw, _ := st.Password()
		c, err := relay.Dial(ctx, a[1], key, proto.RoleViewer)
		check(err)
		v, err := session.Connect(ctx, c, st.ID(), pw, session.ViewerOptions{
			OnFrame: func([]byte) {}, OnCtl: func(session.Ctl) {}, Save: into(a[3]),
			OnItem: func(it session.Item) { fmt.Printf("item %+v\n", it) }})
		check(err)
		fmt.Println("connected")
		check(v.Chat("Chào anh, em gửi file nhé"))
		check(v.SendFile(ctx, "báo cáo.txt", 11, strings.NewReader("hello world")))
		<-v.Done()
		fmt.Println("ended:", v.Err())
	case "secure":
		secure(a[1], a[2], a[3], len(a) > 4 && a[4] == "lock")
	case "use":
		secs, _ := strconv.Atoi(a[4])
		use(a[1], a[2], a[3], secs)
	case "desk":
		desk(a[1], a[2], a[3:])
	case "probe", "pull":
		id, pw := a[2], a[3]
		if a[0] == "probe" {
			st, err := secret.Open(a[2])
			check(err)
			id = st.ID()
			pw, _ = st.Password()
		}
		secs, _ := strconv.Atoi(a[len(a)-1])
		begin := time.Now()
		c, err := relay.Dial(ctx, a[1], key, proto.RoleViewer)
		check(err)
		var n, size, bad atomic.Int64
		var v *session.Viewer
		up := make(chan struct{})
		v, err = session.Connect(ctx, c, id, pw, session.ViewerOptions{
			OnCtl: func(c session.Ctl) {
				if c.T == session.CBlocked {
					fmt.Println("blocked:", c.I)
				}
			},
			OnFrame: func(b []byte) {
				<-up
				f, err := screen.ParseFrame(b)
				if err != nil {
					bad.Add(1)
					return
				}
				for _, r := range f.Rects {
					if r.Move {
						continue
					}
					if _, _, err := image.DecodeConfig(bytes.NewReader(r.Data)); err != nil {
						bad.Add(1)
					}
				}
				n.Add(1)
				size.Add(int64(len(b)))
				v.Send(session.Ctl{T: session.CAck, N: f.Seq})
			}})
		check(err)
		close(up)
		fmt.Printf("connected in %v\n", time.Since(begin).Round(time.Millisecond))
		time.Sleep(time.Duration(secs) * time.Second)
		fmt.Printf("pictures=%d (%.1f/s) KB=%d bad=%d\n", n.Load(), float64(n.Load())/float64(secs), size.Load()/1024, bad.Load())
		v.Close()
	}
}
