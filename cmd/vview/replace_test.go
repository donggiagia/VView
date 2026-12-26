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
	if v := version(0<<48 | 3<<32 | 1<<16); v.String() != "0.3.1" {
		t.Error(v)
	}
	if !(version(0<<48|9<<32) < version(0<<48|10<<32) && version(3<<32|1<<16) > version(3<<32)) {
		t.Error("order")
	}
	// Someone else's program is never taken for VView.
	for _, f := range []string{os.Getenv("SystemRoot") + `\System32\notepad.exe`, "no such file"} {
		if v, ok := versionOf(f); ok {
			t.Errorf("%s: %v", f, v)
		}
	}
}
