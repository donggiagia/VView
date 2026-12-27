package setup

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"

	"vview/internal/about"
)

func TestInstallAndRemove(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Tên có dấu")
	p := Under(dir)
	for range 2 { // the second time over the first
		if err := p.Install(); err != nil {
			t.Fatal(err)
		}
	}
	self, _ := os.Executable()
	a, _ := os.Stat(self)
	if b, err := os.Stat(p.Exe()); err != nil || a.Size() != b.Size() {
		t.Fatal(b, err)
	}
	for _, l := range p.Links {
		if st, err := os.Stat(l); err != nil || st.Size() < 100 {
			t.Error(l, err)
		}
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, listKey+p.regName, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if v, _, _ := k.GetStringValue("DisplayVersion"); v != about.Version {
		t.Error(v)
	}
	k.Close()
	mine := filepath.Join(p.Dir, "ghi chú.txt")
	os.WriteFile(mine, nil, 0o600)
	if err := p.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("someone's own file went too")
	}
	for _, f := range append(p.Links, p.Exe()) {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Error("still there:", f)
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, listKey+p.regName, registry.QUERY_VALUE); err == nil {
		k.Close()
		t.Error("still in the list of programs")
	}
	if err := p.Remove(); err != nil {
		t.Error("a second time:", err)
	}
}
