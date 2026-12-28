package main

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"vview/internal/input"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/secret"
	"vview/internal/session"
)

// board is a clipboard of its own, so that the one of the machine in use can
// be told from it.
type board struct {
	mu   sync.Mutex
	seq  uint32
	text string
}

func (b *board) Seq() uint32          { b.mu.Lock(); defer b.mu.Unlock(); return b.seq }
func (b *board) Get() (string, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.text, nil }
func (b *board) Set(s string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.text = s
	b.seq++
	return nil
}

// use works with the desktop of the VView using dir the way a person would:
// clicks into a window at the middle of the screen that takes text, types,
// copies and listens. The last picture is kept in shot, to compare with what
// the screen really shows. The window's text is up to the caller to check.
func use(server, dir, shot string, secs int) {
	st, err := secret.Open(dir)
	check(err)
	pw, _ := st.Password()
	_, key, _ := ed25519.GenerateKey(nil)
	ctx := context.Background()
	c, err := relay.Dial(ctx, server, key, proto.RoleViewer)
	check(err)
	var mu sync.Mutex
	var img *image.RGBA
	frames, bytes, sounds, bad := 0, 0, 0, 0
	clip := &board{}
	up := make(chan struct{})
	var v *session.Viewer
	v, err = session.Connect(ctx, c, st.ID(), pw, session.ViewerOptions{
		Clip:    clip,
		OnAudio: func([]byte) { mu.Lock(); sounds++; mu.Unlock() },
		OnCtl: func(c session.Ctl) {
			if c.T != session.CCursor {
				fmt.Printf("ctl %s %q %d %v\n", c.T, c.S, c.I, c.Mons)
			}
		},
		OnFrame: func(d []byte) {
			<-up
			f, err := screen.ParseFrame(d)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				bad++
				return
			}
			if img == nil || img.Rect.Dx() != f.W || img.Rect.Dy() != f.H {
				img = image.NewRGBA(image.Rect(0, 0, f.W, f.H))
			}
			screen.Apply(img, f)
			frames++
			bytes += len(d)
			go v.Send(session.Ctl{T: session.CAck, N: f.Seq})
		}})
	check(err)
	close(up)
	fmt.Println("connected,", v.Path())
	do := func(e input.Event) { v.Send(session.Ctl{T: session.CInput, E: &e}); time.Sleep(15 * time.Millisecond) }
	tap := func(codes ...string) {
		for _, c := range codes {
			do(input.Event{T: input.Key, Code: c, Down: true})
		}
		for i := len(codes) - 1; i >= 0; i-- {
			do(input.Event{T: input.Key, Code: codes[i]})
		}
	}
	v.Send(session.Ctl{T: session.CAudio, I: 1})
	time.Sleep(1500 * time.Millisecond)
	do(input.Event{T: input.Move, X: .5, Y: .5})
	do(input.Event{T: input.Button, X: .5, Y: .5, Down: true})
	do(input.Event{T: input.Button, X: .5, Y: .5})
	time.Sleep(300 * time.Millisecond)
	tap("KeyX")
	tap("ShiftLeft", "KeyY")
	tap("Digit7")
	tap("Space")
	for _, r := range "tiếng Việt ổn € 漢" {
		do(input.Event{T: input.Text, S: string(r)})
	}
	do(input.Event{T: input.Text, S: " cả câu"})
	tap("Enter")
	do(input.Event{T: input.Wheel, X: .5, Y: .5, DY: 240})
	clip.Set("chép từ xa")
	// A held key must be let go when the session ends.
	do(input.Event{T: input.Key, Code: "ShiftRight", Down: true})
	time.Sleep(time.Duration(secs) * time.Second)
	text, _ := clip.Get()
	mu.Lock()
	fmt.Printf("pictures=%d KB=%d bad=%d sounds=%d clipboard=%q\n", frames, bytes/1000, bad, sounds, text)
	if img != nil && shot != "" {
		f, err := os.Create(shot)
		check(err)
		png.Encode(f, img)
		f.Close()
	}
	mu.Unlock()
	if !utf8.ValidString(text) || strings.Contains(text, "\x00") {
		fmt.Println("BAD  clipboard text")
	}
	v.Close()
}
