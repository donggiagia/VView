package files

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"báo cáo.docx":                  "báo cáo.docx",
		`..\..\Windows\evil.exe`:        "evil.exe",
		"../../etc/passwd":              "passwd",
		`C:\a\b.txt`:                    "b.txt",
		"C:evil.txt":                    "C_evil.txt",
		"a.txt:hidden.exe":              "a.txt_hidden.exe",
		"con":                           "_con",
		"NUL.txt":                       "_NUL.txt",
		"com1.tar.gz":                   "_com1.tar.gz",
		"comic.txt":                     "comic.txt",
		"dots. . .":                     "dots",
		"..":                            "file",
		"":                              "file",
		"dir/":                          "file",
		"line\r\nbreak\x00.txt":         "linebreak.txt",
		"hoadon\u202Efdp.exe":           "hoadonfdp.exe",
		strings.Repeat("ă", 300) + ".a": strings.Repeat("ă", maxName) + ".a",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func put(t *testing.T, dir, name, text string) string {
	t.Helper()
	in, err := Create(filepath.Join(dir, name), false)
	if err != nil {
		t.Fatal(err)
	}
	in.Write([]byte(text))
	p, err := in.Commit()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReplacesOnlyWhenAsked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "folder")
	for i, want := range []string{"a.txt", "a (2).txt", "a (3).txt"} {
		p := put(t, dir, "a.txt", want)
		if filepath.Base(p) != want {
			t.Fatalf("%d: %s", i, p)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(b) != "a.txt" {
		t.Fatalf("first file changed: %q", b)
	}
	in, err := Create(filepath.Join(dir, "a.txt"), true)
	if err != nil {
		t.Fatal(err)
	}
	in.Write([]byte("mới"))
	if p, err := in.Commit(); err != nil || filepath.Base(p) != "a.txt" {
		t.Fatal(p, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "mới" {
		t.Fatalf("not replaced when asked to: %q", b)
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil || st.Mode().Perm() != 0o644 {
			t.Errorf("rights: %v %v", st.Mode(), err)
		}
	} else if z, err := os.ReadFile(filepath.Join(dir, "a.txt:Zone.Identifier")); err != nil || !strings.Contains(string(z), "ZoneId=3") {
		t.Errorf("not marked as coming from elsewhere: %v", err)
	}
}

func TestAbortLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	in, err := Create(filepath.Join(dir, "a.txt"), false)
	if err != nil {
		t.Fatal(err)
	}
	in.Write([]byte("x"))
	in.Abort()
	if l, _ := os.ReadDir(dir); len(l) != 0 {
		t.Fatalf("left %v", l)
	}
}

func TestFreeWorksBeforeFolderExists(t *testing.T) {
	if n, err := Free(filepath.Join(t.TempDir(), "a", "b")); err != nil || n <= 0 {
		t.Fatal(n, err)
	}
}
