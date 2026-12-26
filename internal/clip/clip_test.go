package clip

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fake struct {
	mu   sync.Mutex
	seq  uint32
	text string
}

func (f *fake) Seq() uint32          { f.mu.Lock(); defer f.mu.Unlock(); return f.seq }
func (f *fake) Get() (string, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.text, nil }
func (f *fake) Set(s string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text = s
	f.seq++
	return nil
}

func TestSync(t *testing.T) {
	b := &fake{text: "bí mật cũ", seq: 5}
	got := make(chan string, 8)
	s := NewSync(b, func(x string) { got <- x })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go s.Run(ctx)
	quiet := func(why string) {
		t.Helper()
		select {
		case x := <-got:
			t.Fatalf("%s: sent %q", why, x)
		case <-time.After(700 * time.Millisecond):
		}
	}
	quiet("old content")
	s.Remote("từ máy kia")
	quiet("echo")
	if x, _ := b.Get(); x != "từ máy kia" {
		t.Fatal(x)
	}
	b.Set("mới")
	select {
	case x := <-got:
		if x != "mới" {
			t.Fatal(x)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("new text not sent")
	}
	s.Hold(true)
	b.Set("chép cho chương trình khác")
	b.Set("chép sau cùng")
	quiet("held")
	s.Hold(false)
	select {
	case x := <-got:
		if x != "chép sau cùng" {
			t.Fatal(x)
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("not sent at once after the hold")
	}
}
