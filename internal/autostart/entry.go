// Package autostart runs VView when the user signs in.
package autostart

import "strings"

// Entry is one program that starts by itself, by the name it is listed under.
type Entry struct{ Name string }

// Default is VView's own entry.
var Default = Entry{"VView"}

// Refresh corrects the entry if the program was moved.
func (e Entry) Refresh() {
	if e.Enabled() {
		e.Set(true)
	}
}

// quoteExec writes a program's path the way the Exec line of a desktop entry
// wants it: quoted, and escaped twice.
func quoteExec(path string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + r.Replace(path) + `"`
}
