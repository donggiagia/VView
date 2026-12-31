package secret

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.OnStart(); err != nil {
		t.Fatal(err)
	}
	return s
}

func pw(s *Store) string { p, _ := s.Password(); return p }

func TestRandomPasswordShape(t *testing.T) {
	for i := 0; i < 200; i++ {
		p := RandomPassword()
		if len(p) != 8 || strings.ContainsAny(p, "0Oo1lI") {
			t.Fatalf("bad password %q", p)
		}
	}
}

func TestPasswordKeptAfterCrash(t *testing.T) {
	d := t.TempDir()
	a := open(t, d)
	a.SetID("123456789")
	b := open(t, d) // no MarkCleanExit: crash or power cut
	if pw(a) != pw(b) || b.ID() != "123456789" || !a.Key().Equal(b.Key()) {
		t.Fatal("identity changed after a crash")
	}
}

func TestRandomPasswordChangesAfterCleanExit(t *testing.T) {
	d := t.TempDir()
	a := open(t, d)
	a.MarkCleanExit()
	b := open(t, d)
	if pw(a) == pw(b) {
		t.Fatal("random password should change after a deliberate exit")
	}
	if c := open(t, d); pw(b) != pw(c) {
		t.Fatal("password must then stay put")
	}
}

func TestDefaultKeptAfterCleanExit(t *testing.T) {
	d := t.TempDir()
	a := open(t, d)
	if err := a.SetDefault("matkhau-cua-toi"); err != nil {
		t.Fatal(err)
	}
	a.Regenerate()
	a.MarkCleanExit()
	if p, def := open(t, d).Password(); p != "matkhau-cua-toi" || !def {
		t.Fatalf("got %q %v", p, def)
	}
}

func TestDefaultMinLength(t *testing.T) {
	s := open(t, t.TempDir())
	old := pw(s)
	if s.SetDefault("1234567") != ErrTooShort || s.SetDefault("  123456  ") != ErrTooShort || pw(s) != old {
		t.Fatal("short password accepted")
	}
	if err := s.SetDefault("mậtkhẩu8"); err != nil {
		t.Fatal(err)
	}
}

func TestUnicodeForms(t *testing.T) {
	if Normalize("m\u1eadt kh\u1ea9u") != Normalize("ma\u0323\u0302t kha\u0302\u0309u") {
		t.Fatal("composed and decomposed forms differ")
	}
}

func TestCorruptFileFallsBackToBackup(t *testing.T) {
	d := t.TempDir()
	a := open(t, d)
	a.SetDefault("matkhau-cua-toi")
	a.SetID("123456789") // the backup now holds the default password
	f := filepath.Join(d, "config.json")
	for _, damage := range [][]byte{nil, []byte("{\"key\":"), bytes.Repeat([]byte{0}, 500)} {
		if err := os.WriteFile(f, damage, 0o600); err != nil {
			t.Fatal(err)
		}
		b := open(t, d)
		if pw(b) != "matkhau-cua-toi" || !a.Key().Equal(b.Key()) {
			t.Fatal("backup not used")
		}
		b.SetID("123456789")
		b.SetSettings(b.Settings())
	}
	// Power cut between the two renames: only the backup exists.
	os.Remove(f)
	if b := open(t, d); pw(b) != "matkhau-cua-toi" {
		t.Fatal("backup not used when the main file is missing")
	}
}

func TestNoPlaintextOnDisk(t *testing.T) {
	d := t.TempDir()
	s := open(t, d)
	s.SetDefault("matkhau-cua-toi")
	s.RememberPeer("987654321", "bi-mat-may-kia")
	if p, ok := s.Peer("987654321"); !ok || p != "bi-mat-may-kia" {
		t.Fatal("peer password lost")
	}
	es, _ := os.ReadDir(d)
	for _, e := range es {
		b, _ := os.ReadFile(filepath.Join(d, e.Name()))
		if bytes.Contains(b, []byte("matkhau")) || bytes.Contains(b, []byte("bi-mat")) {
			t.Fatalf("%s holds a readable password", e.Name())
		}
	}
}

func TestPeersLastUsedFirst(t *testing.T) {
	d := t.TempDir()
	s := open(t, d)
	for _, id := range []string{"111111111", "222222222", "333333333", "111111111"} {
		if err := s.RememberPeer(id, "mk-"+id); err != nil {
			t.Fatal(err)
		}
	}
	s.ForgetPeer("222222222")
	s = open(t, d)
	if got := strings.Join(s.Peers(), " "); got != "111111111 333333333" {
		t.Fatal(got)
	}
	s.d.Recent = nil // as an older version left it
	if got := strings.Join(s.Peers(), " "); got != "111111111 333333333" {
		t.Fatal(got)
	}
	if p, ok := s.Peer("111111111"); !ok || p != "mk-111111111" {
		t.Fatal(p, ok)
	}
	if _, ok := s.Peer("222222222"); ok {
		t.Fatal("forgotten password still there")
	}
}

func TestEasyPasswordsRefused(t *testing.T) {
	for _, p := range []string{"12345678", "87654321", "aaaaaaaa", "11112222", "1234567890", "25121990", "19901225", "matkhau123", "Password1", "abcdefgh", "TeamViewer2024"} {
		if !easy(p) {
			t.Errorf("%q accepted", p)
		}
	}
	for _, p := range []string{"matkhau-cua-toi", "mậtkhẩu8", "xe-dap-xanh", "0909727811", "testpass99", RandomPassword()} {
		if easy(p) {
			t.Errorf("%q refused", p)
		}
	}
}

func TestWakeKeys(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	again := func() *Store {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s.Wake() != "" || s.PeerWake("1") != "" {
		t.Fatal("keys from nowhere")
	}
	s.SetWake("mine")
	s.SetPeerWake("1", "one") // may come before the password is saved
	s.RememberPeer("1", "pw")
	s.SetPeerWake("2", "two")
	if s = again(); s.Wake() != "mine" || s.PeerWake("1") != "one" || s.PeerWake("2") != "two" {
		t.Error(s.Wake(), s.PeerWake("1"), s.PeerWake("2"))
	}
	s.SetWake("")
	s.ForgetPeer("1")
	s.SetPeerWake("2", "")
	if s = again(); s.Wake() != "" || s.PeerWake("1") != "" || s.PeerWake("2") != "" {
		t.Error(s.Wake(), s.PeerWake("1"), s.PeerWake("2"))
	}
}
