package service

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/secret"
	"vview/internal/server"
	"vview/internal/session"
)

// The test program plays the agent too.
func TestMain(m *testing.M) {
	if slices.Contains(os.Args, "--role=agent") {
		if err := RunAgent(); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func TestDecide(t *testing.T) {
	k := situation{known: true}
	with := func(f func(*situation)) situation { s := k; f(&s); return s }
	for _, c := range []struct {
		name string
		s    situation
		want Mode
	}{
		{"never set up", situation{}, Off},
		{"sign-in screen after a restart", k, Main},
		{"closed on purpose, then restarted", with(func(s *situation) { s.quit = true }), Off},
		{"someone else signed in", with(func(s *situation) { s.user = other }), Off},
		{"someone else signed in, owner's VView controlled", with(func(s *situation) { s.user, s.attached, s.active = other, true, true }), Off},
		{"someone else signed in remotely", with(func(s *situation) { s.user, s.inUse = other, true }), Off},
		{"owner at work", with(func(s *situation) { s.user, s.attached = owner, true }), Off},
		{"owner's VView controlled", with(func(s *situation) { s.user, s.attached, s.active = owner, true, true }), Side},
		{"owner signed in, VView not running", with(func(s *situation) { s.user, s.since = owner, time.Second }), Off},
		{"owner just signed in remotely", with(func(s *situation) { s.user, s.inUse, s.since = owner, true, time.Second }), Main},
		{"VView never came", with(func(s *situation) { s.user, s.inUse, s.since = owner, true, handOver }), Off},
		{"owner switched away, VView controlled", with(func(s *situation) { s.attached, s.active = true, true }), Side},
	} {
		if got := decide(c.s); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func me(t *testing.T) *windows.SID {
	s, err := Me()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := person(s)
	if err != nil {
		t.Fatal(err)
	}
	return sid
}

func TestOwnerIsOnePerson(t *testing.T) {
	me(t)
	for _, s := range []string{"S-1-1-0", "S-1-5-32-545", "S-1-5-11", "", "x)(A;;GA;;;WD"} {
		if _, err := person(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestPipeOwner(t *testing.T) {
	sid := me(t)
	name := fmt.Sprintf(`\\.\pipe\VView-test-%d`, os.Getpid())
	l, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: pipeRights(sid.String(), sid.String())})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { b, _ := bufio.NewReader(c).ReadBytes('\n'); c.Write(b) }()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// We are not Windows, so nothing may be told to this pipe.
	if _, err := dial(ctx, name, func(s *windows.SID) bool { return s.IsWellKnown(windows.WinLocalSystemSid) }); !errors.Is(err, ErrImpostor) {
		t.Fatalf("got %v", err)
	}
	c, err := dial(ctx, name, sid.Equals)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := Tell(c, ToCore{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	if s, err := bufio.NewReader(c).ReadString('\n'); err != nil || !strings.Contains(s, `"id":"1"`) {
		t.Fatal(s, err)
	}
}

// Everything but the parts that need Windows' own rights: the owner's VView
// on one side of the pipe, a real agent process on the other.
func TestServiceWithAgent(t *testing.T) {
	srv, err := server.New(server.Options{Quiet: true, ConnectsPerMinute: 1000})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv.Handler())
	defer func() { srv.Close(); hs.Close() }()
	url := strings.Replace(hs.URL, "http", "ws", 1)

	dir := t.TempDir()
	st, err := secret.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	s := &service{store: st, exe: exe, sid: me(t), user: owner, since: time.Now()}
	if s.agent, err = start(exe, 0); err != nil {
		t.Fatal(err)
	}
	a := s.agent
	defer a.end()
	go s.listen(a)

	sid := me(t).String()
	name := fmt.Sprintf(`\\.\pipe\VView-test2-%d`, os.Getpid())
	l, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: pipeRights(sid, sid)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go s.accept(l)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c, err := dial(ctx, name, me(t).Equals)
	if err != nil {
		t.Fatal(err)
	}
	in := bufio.NewScanner(c)
	hear := func(what string, ok func(ToCore) bool) ToCore {
		t.Helper()
		c.SetReadDeadline(time.Now().Add(10 * time.Second))
		for in.Scan() {
			var m ToCore
			if json.Unmarshal(in.Bytes(), &m) == nil && ok(m) {
				return m
			}
		}
		t.Fatalf("%s: %v", what, in.Err())
		return ToCore{}
	}
	_, mainKey, _ := ed25519.GenerateKey(nil)
	_, viewKey, _ := ed25519.GenerateKey(nil)
	join := func(to string) (*session.Viewer, error) {
		v, err := relay.Dial(ctx, url, viewKey, proto.RoleViewer)
		if err != nil {
			t.Fatal(err)
		}
		return session.Connect(ctx, v, to, "matkhau-thu-9", session.ViewerOptions{OnCtl: func(session.Ctl) {}, OnFrame: func([]byte) {}})
	}
	v, err := relay.Dial(ctx, url, viewKey, proto.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	viewer := v.ID
	v.Close()

	m := FromCore{Key: mainKey, Server: url, Password: "matkhau-thu-9", Lang: "vi"}
	Tell(c, m)
	if got := hear("hello", func(ToCore) bool { return true }); got.ID != "" || got.Version == "" {
		t.Errorf("%+v", got)
	}
	m.Active = viewer
	Tell(c, m)
	side := hear("secure screens", func(m ToCore) bool { return m.ID != "" }).ID
	live, err := join(side)
	if err != nil {
		t.Fatal(err)
	}
	m.Active = "" // the main session ended, and so does this one
	Tell(c, m)
	hear("gone", func(m ToCore) bool { return m.ID == "" })
	select {
	case <-live.Done():
	case <-time.After(10 * time.Second):
		t.Error("the secure session goes on alone")
	}

	// VView is gone and nobody is signed in: the machine's own ID answers.
	c.Close()
	h, err := relay.Dial(ctx, url, mainKey, proto.RoleHost)
	if err != nil {
		t.Fatal(err)
	}
	mainID := h.ID
	h.Close()
	time.Sleep(300 * time.Millisecond)
	if _, err := join(mainID); !errors.Is(err, session.ErrOffline) {
		t.Errorf("shown while the owner is signed in without VView: %v", err)
	}
	s.mu.Lock()
	s.user = nobody
	s.direct()
	s.mu.Unlock()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if live, err = join(mainID); err == nil {
			live.Close()
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}

	// All this is still known after a restart, but not readable on disk.
	again := &service{store: st}
	again.recall()
	if !again.known || again.said.Password != m.Password || again.said.Active != "" {
		t.Error("forgotten")
	}
	b, _ := os.ReadFile(dir + `\config.json`)
	if strings.Contains(string(b), m.Password) {
		t.Error("password in the clear")
	}
}

// The folder is closed whether it is new or was there before.
func TestClosedFolder(t *testing.T) {
	dir := t.TempDir() + `\data`
	for _, made := range []string{"new", "existing"} {
		if made == "existing" {
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := closedFolder(dir); err != nil {
			t.Fatal(made, err)
		}
		sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(made, err)
		}
		if s := sd.String(); !strings.HasPrefix(s, "D:P") || strings.Count(s, "(") != 2 || !strings.Contains(s, ";;;SY)") || !strings.Contains(s, ";;;BA)") {
			t.Errorf("%s: %s", made, s)
		}
		// Open it again: without administrator rights we are shut out too, but
		// the maker of a folder may always change its rights.
		open, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)")
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := open.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
			t.Fatal(made, err)
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(made, err)
		}
	}
}
