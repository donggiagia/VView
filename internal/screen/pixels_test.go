package screen

import (
	"bytes"
	"testing"
)

func TestFromBGRX(t *testing.T) {
	dst := make([]byte, 8)
	fromBGRX(dst, []byte{1, 2, 3, 0, 40, 50, 60, 99, 7, 7, 7, 7})
	if want := []byte{3, 2, 1, 255, 60, 50, 40, 255}; !bytes.Equal(dst, want) {
		t.Fatal(dst)
	}
}

func TestCursorNames(t *testing.T) {
	for in, want := range map[string]string{"left_ptr": "default", "xterm": "text", "text": "text", "hand2": "pointer",
		"nw-resize": "nw-resize", "": "default", "sideways": "default", "url(x)": "default", " ": "default"} {
		if got := cssCursor(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for x, css := range cursorNames {
		if cssCursor(css) != css {
			t.Errorf("%s gives %s, which pages do not know", x, css)
		}
	}
}
