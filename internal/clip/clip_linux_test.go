package clip

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Runs only where nobody works: see .github/workflows.
func TestClipboardWithAnotherProgram(t *testing.T) {
	if os.Getenv("VVIEW_LIVE") == "" {
		t.Skip("uses the real clipboard")
	}
	s := System()
	long := strings.Repeat("Tiếng Việt dài ", 20000)[:MaxText/3]
	long = strings.ToValidUTF8(long, "")
	for _, text := range []string{"xin chào Việt Nam", long} {
		if err := s.Set(text); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("xclip", "-selection", "clipboard", "-o").Output()
		if err != nil || string(out) != text {
			t.Fatalf("another program got %d bytes of %d: %v", len(out), len(text), err)
		}
		before := s.Seq()
		c := exec.Command("xclip", "-selection", "clipboard", "-i")
		c.Stdin = strings.NewReader("lại " + text)
		if err := c.Run(); err != nil {
			t.Fatal(err)
		}
		for i := 0; s.Seq() == before; i++ {
			if i > 100 {
				t.Fatal("change not noticed")
			}
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		if got, err := s.Get(); err != nil || got != "lại "+text {
			t.Fatalf("got %d bytes of %d: %v", len(got), len(text)+5, err)
		}
	}
}
