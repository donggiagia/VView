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
