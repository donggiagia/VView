package input

const ext = 0xE000

// scancodes maps KeyboardEvent.code to PC set 1 scancodes. Scancodes are
// physical, so the remote machine's own layout and Vietnamese input method
// decide what is typed.
var scancodes = map[string]uint16{
	"Escape": 0x01, "Digit1": 0x02, "Digit2": 0x03, "Digit3": 0x04, "Digit4": 0x05, "Digit5": 0x06,
	"Digit6": 0x07, "Digit7": 0x08, "Digit8": 0x09, "Digit9": 0x0A, "Digit0": 0x0B, "Minus": 0x0C,
	"Equal": 0x0D, "Backspace": 0x0E, "Tab": 0x0F,
	"KeyQ": 0x10, "KeyW": 0x11, "KeyE": 0x12, "KeyR": 0x13, "KeyT": 0x14, "KeyY": 0x15, "KeyU": 0x16,
	"KeyI": 0x17, "KeyO": 0x18, "KeyP": 0x19, "BracketLeft": 0x1A, "BracketRight": 0x1B, "Enter": 0x1C,
	"ControlLeft": 0x1D, "KeyA": 0x1E, "KeyS": 0x1F, "KeyD": 0x20, "KeyF": 0x21, "KeyG": 0x22,
	"KeyH": 0x23, "KeyJ": 0x24, "KeyK": 0x25, "KeyL": 0x26, "Semicolon": 0x27, "Quote": 0x28,
	"Backquote": 0x29, "ShiftLeft": 0x2A, "Backslash": 0x2B, "KeyZ": 0x2C, "KeyX": 0x2D, "KeyC": 0x2E,
	"KeyV": 0x2F, "KeyB": 0x30, "KeyN": 0x31, "KeyM": 0x32, "Comma": 0x33, "Period": 0x34, "Slash": 0x35,
	"ShiftRight": 0x36, "NumpadMultiply": 0x37, "AltLeft": 0x38, "Space": 0x39, "CapsLock": 0x3A,
	"F1": 0x3B, "F2": 0x3C, "F3": 0x3D, "F4": 0x3E, "F5": 0x3F, "F6": 0x40, "F7": 0x41, "F8": 0x42,
	"F9": 0x43, "F10": 0x44, "ScrollLock": 0x46,
	"Numpad7": 0x47, "Numpad8": 0x48, "Numpad9": 0x49, "NumpadSubtract": 0x4A, "Numpad4": 0x4B,
	"Numpad5": 0x4C, "Numpad6": 0x4D, "NumpadAdd": 0x4E, "Numpad1": 0x4F, "Numpad2": 0x50,
	"Numpad3": 0x51, "Numpad0": 0x52, "NumpadDecimal": 0x53, "IntlBackslash": 0x56,
	"F11": 0x57, "F12": 0x58, "F13": 0x64, "F14": 0x65, "F15": 0x66, "F16": 0x67, "F17": 0x68,
	"F18": 0x69, "F19": 0x6A, "F20": 0x6B, "F21": 0x6C, "F22": 0x6D, "F23": 0x6E, "F24": 0x76,
	"NumpadEnter": ext | 0x1C, "ControlRight": ext | 0x1D, "NumpadDivide": ext | 0x35,
	"PrintScreen": ext | 0x37, "AltRight": ext | 0x38, "NumLock": ext | 0x45,
	"Home": ext | 0x47, "ArrowUp": ext | 0x48, "PageUp": ext | 0x49, "ArrowLeft": ext | 0x4B,
	"ArrowRight": ext | 0x4D, "End": ext | 0x4F, "ArrowDown": ext | 0x50, "PageDown": ext | 0x51,
	"Insert": ext | 0x52, "Delete": ext | 0x53, "MetaLeft": ext | 0x5B, "MetaRight": ext | 0x5C,
	"ContextMenu": ext | 0x5D,
}

// evdev has the Linux key codes of the keys whose scancodes start with E0.
// All other keys up to F12 have the same number in both worlds.
var evdev = map[uint16]uint8{
	0x1C: 96, 0x1D: 97, 0x35: 98, 0x37: 99, 0x38: 100, 0x45: 69, 0x47: 102, 0x48: 103, 0x49: 104, 0x4B: 105, 0x4D: 106,
	0x4F: 107, 0x50: 108, 0x51: 109, 0x52: 110, 0x53: 111, 0x5B: 125, 0x5C: 126, 0x5D: 127,
}

// xKeycode is the number X11 has for a key, or 0.
func xKeycode(code string) uint8 {
	const offset = 8 // X leaves the first ones out
	sc, ok := scancodes[code]
	switch {
	case !ok:
		return 0
	case sc&ext != 0:
		if k := evdev[sc&^ext]; k != 0 {
			return k + offset
		}
		return 0
	case sc <= 0x58:
		return uint8(sc) + offset
	case sc >= 0x64 && sc <= 0x6E: // F13 to F23
		return uint8(sc-0x64) + 183 + offset
	case sc == 0x76: // F24
		return 194 + offset
	}
	return 0
}

// keysym is what X11 calls a character.
func keysym(r rune) uint32 {
	switch {
	case r == '\n' || r == '\r':
		return 0xff0d // Return
	case r == '\t':
		return 0xff09
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r < 0x100:
		return uint32(r)
	}
	return 0x01000000 | uint32(r)
}
