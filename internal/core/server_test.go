package core

import (
	"testing"

	"vview/internal/about"
)

func TestServerKind(t *testing.T) {
	defer func(s string) { about.DefaultServer = s }(about.DefaultServer)
	about.DefaultServer = "vview.example.com"
	for in, want := range map[string]string{
		"":                               "",
		"vview.example.com":              "vview",
		"https://VView.example.com/":     "vview",
		"192.168.1.10:8750":              "own",
		"vview.example.com.elsewhere.vn": "own",
	} {
		if got := serverKind(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	about.DefaultServer = ""
	if got := serverKind("vview.example.com"); got != "own" {
		t.Error(got)
	}
}
