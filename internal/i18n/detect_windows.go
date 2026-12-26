package i18n

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Detect guesses the user's language. How dates are written says more than
// the language of Windows itself, which is often left in English.
func Detect() string {
	var names []string
	buf := make([]uint16, 85) // LOCALE_NAME_MAX_LENGTH
	p := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")
	if n, _, _ := p.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n > 0 {
		names = append(names, windows.UTF16ToString(buf))
	}
	ui, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return Pick(append(names, ui...)...)
}
