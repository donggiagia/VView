package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"vview/internal/audio"
)

// items follows a conversation the way a window does.
type items struct {
	mu   sync.Mutex
	list []Item
}

func newItems() *items { return &items{} }

func (l *items) add(it Item) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.list {
		if l.list[i].ID == it.ID {
			l.list[i] = it
			return
		}
	}
	l.list = append(l.list, it)
}

func (l *items) last() Item {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.list) == 0 {
		return Item{}
	}
	return l.list[len(l.list)-1]
}

// fakeSound plays one steady level.
func fakeSound(ctx context.Context, out func([]int16)) error {
	pcm := make([]int16, audio.PacketFrames*audio.Channels)
	for i := range pcm {
		pcm[i] = 1000
	}
	for ctx.Err() == nil {
		out(pcm)
		time.Sleep(5 * time.Millisecond)
	}
	return nil
}

func start(t *testing.T) (*rig, *view) {
	t.Helper()
	r := newRig(t)
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	return r, v
}

func TestChatBothWays(t *testing.T) {
	r, v := start(t)
	if err := v.Chat("chào anh\nem đây"); err != nil {
		t.Fatal(err)
	}
	wait(t, "message at host", func() bool { it := r.items.last(); return it.Text == "chào anh\nem đây" && !it.Mine })
	if it := v.items.last(); it.Text != "chào anh\nem đây" || !it.Mine {
		t.Fatalf("own copy: %+v", it)
	}
	if err := r.host.Chat("chào em"); err != nil {
		t.Fatal(err)
	}
	wait(t, "message at viewer", func() bool { it := v.items.last(); return it.Text == "chào em" && !it.Mine })
	if err := v.Chat(strings.Repeat("ơ", MaxChat+1)); err != ErrTooLong {
		t.Fatalf("got %v", err)
	}
	wait(t, "caps", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		for _, c := range v.ctls {
			if c.T == CCaps && c.S == caps {
				return true
			}
		}
		return false
	})
	v.Close()
	wait(t, "end", func() bool { return r.host.Active() == "" })
	if err := r.host.Chat("còn đó không"); err != ErrNoSession {
		t.Fatalf("got %v", err)
	}
}

func noise(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(int64(n))).Read(b)
	return b
}

func same(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs: %d bytes, want %d", path, len(got), len(want))
	}
}

func TestFilesBothWays(t *testing.T) {
	r, v := start(t)
	ctx := context.Background()
	for _, n := range []int{0, 1, chunk, chunk + 1, 8<<20 + 7} {
		b := noise(n)
		if err := v.SendFile(ctx, `..\hóa đơn.pdf`, int64(n), bytes.NewReader(b)); err != nil {
			t.Fatalf("%d bytes to host: %v", n, err)
		}
		it := r.items.last()
		if it.State != FileDone || it.Done != int64(n) || it.Mine {
			t.Fatalf("host shows %+v", it)
		}
		same(t, filepath.Join(r.dir, it.Name), b)
	}
	if l, _ := os.ReadDir(r.dir); len(l) != 5 || l[0].Name() != "hóa đơn (2).pdf" {
		t.Fatalf("folder holds %v", l)
	}

	// Several at once, and the mouse still works meanwhile.
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := noise(3<<20 + i)
			name := string(rune('a'+i)) + ".bin"
			if err := r.host.SendFile(ctx, name, int64(len(b)), bytes.NewReader(b)); err != nil {
				t.Errorf("%s: %v", name, err)
				return
			}
			got, _ := os.ReadFile(filepath.Join(v.dir, name))
			if !bytes.Equal(got, b) {
				t.Errorf("%s differs", name)
			}
		}()
	}
	wg.Wait()
}

func TestStoppingFiles(t *testing.T) {
	r, v := start(t)
	ctx := context.Background()
	stuck := func(n int) (io.Reader, *io.PipeWriter) { // a file whose rest never comes
		pr, pw := io.Pipe()
		go pw.Write(noise(n))
		return pr, pw
	}
	result := make(chan error, 1)

	rd, pw := stuck(100000)
	go func() { result <- v.SendFile(ctx, "a", 1<<20, rd) }()
	wait(t, "file under way", func() bool { return r.items.last().State == FileMoving })
	time.Sleep(50 * time.Millisecond)
	v.CancelFile(v.items.last().ID)
	pw.Close() // the page stops reading its file as well
	if err := <-result; err != errStopped {
		t.Fatalf("sender: %v", err)
	}
	wait(t, "host sees it stopped", func() bool { return r.items.last().State == FileStopped })

	rd, pw = stuck(1 << 20)
	go func() { result <- v.SendFile(ctx, "b", 100<<20, io.MultiReader(rd, bytes.NewReader(noise(99<<20)))) }()
	wait(t, "second under way", func() bool { it := r.items.last(); return it.Name == "b" && it.State == FileMoving })
	r.host.CancelFile(r.items.last().ID)
	time.Sleep(200 * time.Millisecond)
	pw.Close()
	if err := <-result; err == nil || err.Error() != errStopped.Error() {
		t.Fatalf("receiver stopped it, sender got %v", err)
	}

	if err := v.SendFile(ctx, "c", 1<<60, strings.NewReader("")); err == nil || err.Error() != errNoSpace.Error() {
		t.Fatalf("too big: %v", err)
	}
	if err := v.SendFile(ctx, "d", 10, strings.NewReader("short")); err != errRead {
		t.Fatalf("shorter than promised: %v", err)
	}

	rd, pw = stuck(1000)
	defer pw.Close()
	go func() { result <- v.SendFile(ctx, "e", 1<<20, rd) }()
	wait(t, "last under way", func() bool { it := r.items.last(); return it.Name == "e" && it.State == FileMoving })
	r.host.Disconnect()
	pw.Close()
	if err := <-result; !errors.Is(err, ErrLost) {
		t.Fatalf("session ended: %v", err)
	}
	wait(t, "nothing left behind", func() bool { l, _ := os.ReadDir(r.dir); return len(l) == 0 })
}

// Nothing is taken without the user agreeing, and an offer can be withdrawn.
func TestAskingAboutFiles(t *testing.T) {
	r, v := start(t)
	ctx := context.Background()
	asked, answer, gone := make(chan Item, 10), make(chan Answer), make(chan struct{}, 10)
	r.host.opt.Save = nil // read when a session starts
	v.Close()
	wait(t, "end", func() bool { return r.host.Active() == "" })
	r.host.opt.Save = func(ctx context.Context, it Item) Answer {
		asked <- it
		select {
		case a := <-answer:
			return a
		case <-ctx.Done():
			gone <- struct{}{}
			return Answer{}
		}
	}
	v, err := r.connect(key(), pass)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	send := func(name string) { go func() { result <- v.SendFile(ctx, name, 3, strings.NewReader("abc")) }() }
	empty := func() {
		t.Helper()
		if l, _ := os.ReadDir(r.dir); len(l) != 0 {
			t.Fatalf("folder holds %v", l)
		}
	}

	send("một.txt")
	if it := <-asked; it.Name != "một.txt" || it.Size != 3 || it.State != FileAsking {
		t.Fatalf("asked about %+v", it)
	}
	wait(t, "sender waits", func() bool { return v.items.last().State == FileAsking })
	empty()
	answer <- Answer{}
	if err := <-result; err == nil || err.Error() != errDeclined.Error() {
		t.Fatalf("declined, sender got %v", err)
	}
	empty()

	send("hai.txt")
	<-asked
	v.CancelFile(v.items.last().ID)
	if err := <-result; err != errStopped {
		t.Fatal(err)
	}
	<-gone

	// Bytes sent without waiting for the answer are not taken either.
	send("ba.txt")
	<-asked
	v.talk.mu.Lock()
	n := v.talk.out.n
	v.talk.mu.Unlock()
	v.talk.dc.Send(append(binary.BigEndian.AppendUint32([]byte{chunkData}, n), "abc"...))
	if err := <-result; err == nil || err.Error() != errDamaged.Error() {
		t.Fatalf("pushed: %v", err)
	}
	<-gone
	empty()

	other := t.TempDir()
	send("bốn.txt")
	<-asked
	answer <- Answer{Path: filepath.Join(other, "tên khác.txt"), Rest: true}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	same(t, filepath.Join(other, "tên khác.txt"), []byte("abc"))
	if it := r.items.last(); it.Path != filepath.Join(other, "tên khác.txt") {
		t.Errorf("shown as %+v", it)
	}
	for _, want := range []string{"năm.txt", "năm (2).txt"} {
		send("năm.txt")
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		same(t, filepath.Join(other, want), []byte("abc"))
	}
	if len(asked) != 0 {
		t.Error("asked again")
	}
	empty()
}

func TestSoundOnAndOff(t *testing.T) {
	_, v := start(t)
	heard := func() int { v.mu.Lock(); defer v.mu.Unlock(); return len(v.sound) }
	time.Sleep(100 * time.Millisecond)
	if n := heard(); n != 0 {
		t.Fatalf("%d packets before anyone asked", n)
	}
	v.Send(Ctl{T: CAudio, I: 1})
	wait(t, "sound", func() bool { return heard() > 20 })
	v.mu.Lock()
	b := v.sound[20]
	v.mu.Unlock()
	if _, pcm := audio.Decode(b); len(pcm) == 0 || pcm[100] < 900 || pcm[100] > 1100 {
		t.Fatal("not the sound that was played")
	}
	v.Send(Ctl{T: CAudio})
	time.Sleep(200 * time.Millisecond)
	n := heard()
	time.Sleep(200 * time.Millisecond)
	if heard() != n {
		t.Fatal("still sending after it was turned off")
	}
	v.Send(Ctl{T: CAudio, I: 1})
	wait(t, "sound again", func() bool { return heard() > n+5 })
}

func TestRestart(t *testing.T) {
	r, v := start(t)
	v.Send(Ctl{T: CRestart, I: 1})
	select {
	case force := <-r.forced:
		if !force {
			t.Fatal("lost the choice to force")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not restarted")
	}
	wait(t, "answer", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return slices.ContainsFunc(v.ctls, func(c Ctl) bool { return c.T == CRestart && c.S == "" })
	})
}
