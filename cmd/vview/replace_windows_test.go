package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUsing(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "vview.log"))
	if err != nil {
		t.Fatal(err)
	}
	mine := func() bool {
		list, err := using(f.Name(), f.Name()+".old") // the second does not exist
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			if p.pid == uint32(os.Getpid()) {
				return true
			}
		}
		return false
	}
	if !mine() {
		t.Error("open file not seen")
	}
	f.Close()
	if mine() {
		t.Error("closed file still listed")
	}
}

func TestVersionOf(t *testing.T) {
	// Someone else's program is never taken for VView.
	for _, f := range []string{os.Getenv("SystemRoot") + `\System32\notepad.exe`, "no such file"} {
		if v, ok := versionOf(f); ok {
			t.Errorf("%s: %v", f, v)
		}
	}
}
