package screen

import "testing"

func TestGDIGrab(t *testing.T) {
	s, err := NewGDI()
	if err != nil {
		t.Skip(err)
	}
	defer s.Close()
	img, err := s.Grab()
	if err == ErrBlocked {
		t.Skip("screen is locked")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, m := s.Current(); img.Rect.Dx() != m.W || img.Rect.Dy() != m.H {
		t.Fatalf("%v vs %+v", img.Rect, m)
	}
	s.Select(99)
	if _, m := s.Current(); !m.Primary {
		t.Fatal("bad index should select the primary monitor")
	}
}

func BenchmarkGDIGrab(b *testing.B) {
	s, err := NewGDI()
	if err != nil {
		b.Skip(err)
	}
	defer s.Close()
	for b.Loop() {
		s.Grab()
	}
}
