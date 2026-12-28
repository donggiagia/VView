package main

import "testing"

func TestVersion(t *testing.T) {
	if v := version(0<<48 | 3<<32 | 1<<16); v.String() != "0.3.1" {
		t.Error(v)
	}
	if !(version(0<<48|9<<32) < version(0<<48|10<<32) && version(3<<32|1<<16) > version(3<<32)) {
		t.Error("order")
	}
	if v, ok := parseVersion("0.3.10\n"); !ok || v != 3<<32|10<<16 {
		t.Error(v, ok)
	}
	for _, s := range []string{"", "1.2", "1.2.x", "1.2.3.4", "1.2.70000"} {
		if v, ok := parseVersion(s); ok {
			t.Error(s, v)
		}
	}
}
