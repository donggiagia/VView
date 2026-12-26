package about

import (
	"os"
	"strings"
	"testing"
)

func TestCopyrightText(t *testing.T) {
	b, err := os.ReadFile("../../docs/superpowers/specs/2026-12-26-vview-design.md")
	if err != nil {
		t.Skip(err)
	}
	if !strings.Contains(string(b), "> "+Copyright+"\n") {
		t.Fatal("copyright text differs from the approved wording")
	}
}

func TestFilePropertiesMatch(t *testing.T) {
	b, err := os.ReadFile("../../winres/winres.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), Copyright) || !strings.Contains(string(b), `"FileVersion": "`+Version+`"`) {
		t.Fatal("winres.json is out of date")
	}
}
