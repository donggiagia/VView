package report

import (
	"log"
	"os"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"2026/12/28 19:31:22 online as 123456789":                       "2026/12/28 19:31:22 online as …789",
		"viewing 123 456 789, direct":                                   "viewing …789, direct",
		"read tcp 192.168.1.5:50000->104.21.3.4:443: reset":             "read tcp <lan>:50000->104.21.3.4:443: reset",
		"dial tcp [2606:4700:3030::6815:1]:443: no route":               "dial tcp [<ip>]:443: no route",
		"from fe80::1%eth0 and 127.0.0.1:80":                            "from <lan> and 127.0.0.1:80",
		"a.b+c@mail.example.com said no":                                "<email> said no",
		`open C:\Users\Le Van A\AppData\x: denied`:                      `open C:\Users\<user>\AppData\x: denied`,
		"open /home/lan/.config/x: denied":                              "open /home/<user>/.config/x: denied",
		"sent 180 pictures, 1234567 KB, 12ms, version 131.0.2903.86":    "sent 180 pictures, 1234567 KB, 12ms, version 131.0.2903.86",
		"windows: 10.0.19045.5247 Professional 22H2, up for: 100h30m0s": "windows: 10.0.19045.5247 Professional 22H2, up for: 100h30m0s",
	} {
		want = strings.ReplaceAll(want, "104.21.3.4", "<ip>")
		if got := Clean(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestServerName(t *testing.T) {
	defer func() { server = named("") }()
	for _, addr := range []string{"vview.example.com", "https://vview.example.com/", "wss://VView.example.com:443/ws"} {
		server = named(addr)
		in := `Get "https://vview.example.com/ws": dial tcp: lookup vview.example.com on 192.168.1.1:53: no such host`
		if got := Clean(in); got != `Get "https://<server>/ws": dial tcp: lookup <server> on <lan>:53: no such host` {
			t.Errorf("%s: %s", addr, got)
		}
	}
	for _, addr := range []string{"", "ws://127.0.0.1:8750/ws", "MAY-CHU"} {
		if named(addr) != nil {
			t.Errorf("%q", addr)
		}
	}
}

func TestFile(t *testing.T) {
	dir := t.TempDir()
	w, err := OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.File().Close()
	l := log.New(w, "[core 1] ", log.LstdFlags)
	l.Print("session started by 111222333 at 8.8.4.4")
	w.File().WriteString("panic: /home/someone/x\n") // as the runtime does in a crash
	if b, _ := os.ReadFile(logName(dir)); strings.Contains(string(b), "111222333") || strings.Contains(string(b), "8.8.4.4") {
		t.Errorf("in the log: %s", b)
	}
	p, err := Save(dir, "444555666", []Part{{"State", []string{"id: 444555666", "online: true"}}}, dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if !strings.HasSuffix(p, "-666.txt") {
		t.Error(p)
	}
	for _, want := range []string{"online: true", "session started by …333 at <ip>", "/home/<user>/x", "== System ==", "network: "} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	host, _ := os.Hostname()
	for _, bad := range []string{"444555666", "111222333", "someone", host} {
		if strings.Contains(s, bad) {
			t.Errorf("%q in\n%s", bad, s)
		}
	}
	t.Log(s)
}
