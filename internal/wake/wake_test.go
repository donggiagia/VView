package wake

import (
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/url"
	"testing"
	"time"
)

func TestCalls(t *testing.T) {
	k, now := NewKey(), time.Now()
	c := Call(k, now)
	if !Valid(k) || Valid("x") || Valid(k+"AA") {
		t.Fatal("keys are not told apart")
	}
	if !Check(k, c, now) || !Check(k, c, now.Add(10*time.Minute)) || !Check(k, c, now.Add(-10*time.Minute)) {
		t.Error("a good call is refused")
	}
	if Check(k, c, now.Add(time.Hour)) || Check(NewKey(), c, now) || Check(k, c[1:], now) || Check(k, nil, now) || Check("", c, now) {
		t.Error("a bad call is taken")
	}
	c[20] ^= 1
	if Check(k, c, now) {
		t.Error("a changed call is taken")
	}
	if Topic(k) != Topic(k) || Topic(k) == Topic(NewKey()) || len(Topic(k)) != 22 {
		t.Error(Topic(k))
	}
}

// The app's own test has the same numbers.
func TestSameAsTheApp(t *testing.T) {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(i)
	}
	k := base64.RawURLEncoding.EncodeToString(b)
	if got := Topic(k); got != "T0h0Y9kMwJwRBRcJ3SMQ9g" {
		t.Error(got)
	}
	call, _ := hex.DecodeString("0000019b700000000102030405060708" + "189216a57c00e5393ae7ba681b7fcd57d4992e754f7ad7675dcf4f7e5275eaf1")
	if !Check(k, call, time.UnixMilli(0x19b70000000)) {
		t.Error("the call is refused")
	}
}

func TestLink(t *testing.T) {
	k := NewKey()
	u, err := url.Parse(Link("vview.example.com", k, net.HardwareAddr{1, 2, 3, 4, 5, 0xff}, "Máy & tôi"))
	if err != nil || u.Scheme != "vview-wake" || u.Host != "add" {
		t.Fatal(u, err)
	}
	if q := u.Query(); q.Get("s") != "vview.example.com" || q.Get("k") != k || q.Get("m") != "0102030405ff" || q.Get("n") != "Máy & tôi" {
		t.Error(q)
	}
}
