package ui

import (
	"testing"
	"unsafe"
)

func TestChosenKeepsTheEnding(t *testing.T) {
	for _, c := range []struct {
		path, name, want string
		replace          bool
	}{
		{`D:\a\hoadon.pdf.exe`, "hoadon.pdf.exe", `D:\a\hoadon.pdf.exe`, true},
		{`D:\a\hoadon.pdf`, "hoadon.pdf.exe", `D:\a\hoadon.pdf.exe`, false},
		{`D:\a\khác.txt`, "hoadon.pdf", `D:\a\khác.txt`, true},
		{`D:\a\README`, "README", `D:\a\README`, true},
	} {
		if p, r := chosen(c.path, c.name); p != c.want || r != c.replace {
			t.Errorf("%s: %s %v", c.path, p, r)
		}
	}
	if n := unsafe.Sizeof(openFileName{}); n != 152 {
		t.Errorf("OPENFILENAMEW is %d bytes", n)
	}
}
