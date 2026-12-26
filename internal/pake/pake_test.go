package pake

import "testing"

func run(t *testing.T, vpw, hpw, vHost, hHost string) (*Keys, *Keys, error) {
	t.Helper()
	v, a, err := Start(vpw, "111111111", vHost)
	if err != nil {
		t.Fatal(err)
	}
	b, h, err := Respond(hpw, "111111111", hHost, a)
	if err != nil {
		t.Fatal(err)
	}
	ca, vk, err := v.Finish(b)
	if err != nil {
		t.Fatal(err)
	}
	cb, hk, err := h.Verify(ca)
	if err != nil {
		return nil, nil, err
	}
	return vk, hk, vk.CheckHost(cb)
}

func TestHandshakeOK(t *testing.T) {
	v, h, err := run(t, "abc23456", "abc23456", "222222222", "222222222")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if p, err := h.Open(v.Seal([]byte("hi"))); err != nil || string(p) != "hi" {
			t.Fatal(err)
		}
		if p, err := v.Open(h.Seal([]byte("yo"))); err != nil || string(p) != "yo" {
			t.Fatal(err)
		}
	}
}

func TestWrongPassword(t *testing.T) {
	if _, _, err := run(t, "abc23456", "abc23457", "222222222", "222222222"); err != ErrMismatch {
		t.Fatal(err)
	}
}

func TestDifferentIDsFail(t *testing.T) {
	if _, _, err := run(t, "abc23456", "abc23456", "222222222", "333333333"); err != ErrMismatch {
		t.Fatal(err)
	}
}

func TestSealTamperAndReplay(t *testing.T) {
	v, h, err := run(t, "abc23456", "abc23456", "222222222", "222222222")
	if err != nil {
		t.Fatal(err)
	}
	c := v.Seal([]byte("one"))
	bad := append([]byte(nil), c...)
	bad[0] ^= 1
	if _, err := h.Open(bad); err != ErrTampered {
		t.Fatal("tampered message accepted")
	}
	if _, err := v.Open(c); err != ErrTampered {
		t.Fatal("reflected message accepted")
	}
	if _, err := h.Open(c); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Open(c); err != ErrTampered {
		t.Fatal("replay accepted")
	}
}

func TestGarbageDoesNotPanic(t *testing.T) {
	for _, g := range [][]byte{nil, {1}, make([]byte, 32), make([]byte, 48), make([]byte, 500)} {
		if _, _, err := Respond("abc23456", "1", "2", g); err == nil {
			t.Errorf("accepted %d garbage bytes", len(g))
		}
	}
}
