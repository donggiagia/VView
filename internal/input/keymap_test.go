package input

import "testing"

func TestXKeycodes(t *testing.T) {
	seen := map[uint8]string{}
	for c := range scancodes {
		k := xKeycode(c)
		if k == 0 {
			t.Errorf("%s has no X keycode", c)
		}
		if o, ok := seen[k]; ok {
			t.Errorf("%s and %s share X keycode %d", c, o, k)
		}
		seen[k] = c
	}
	// As printed by xev on an ordinary PC.
	for c, want := range map[string]uint8{"Escape": 9, "KeyA": 38, "Space": 65, "Enter": 36, "ArrowUp": 111, "Delete": 119,
		"MetaLeft": 133, "ControlRight": 105, "AltRight": 108, "F12": 96, "F13": 191, "F24": 202, "NumLock": 77, "Numpad0": 90,
		"IntlBackslash": 94, "PrintScreen": 107, "Nope": 0} {
		if got := xKeycode(c); got != want {
			t.Errorf("%s: %d, want %d", c, got, want)
		}
	}
}

func TestKeysyms(t *testing.T) {
	for r, want := range map[rune]uint32{'a': 0x61, 'é': 0xe9, 'ạ': 0x1001ea1, 'Đ': 0x1000110, '\n': 0xff0d, 0: 0, 0x85: 0} {
		if got := keysym(r); got != want {
			t.Errorf("%q: %#x, want %#x", r, got, want)
		}
	}
}

func TestNotches(t *testing.T) {
	rest := 0
	for i, c := range [][3]int{{60, 0, 0}, {60, 0, 1}, {-120, 1, 0}, {-60, 0, 0}, {300, 0, 2}, {60, 0, 1}} {
		if b, o := notches(&rest, c[0]); b != c[1] || o != c[2] {
			t.Errorf("step %d: %d back, %d on", i, b, o)
		}
	}
}
