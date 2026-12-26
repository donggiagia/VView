// Package autostart runs VView when the user signs in to Windows.
package autostart

import (
	"errors"
	"os"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// Entry is one value under the user's Run key.
type Entry struct{ Name string }

// Default is VView's own entry.
var Default = Entry{"VView"}

func command() (string, error) {
	exe, err := os.Executable()
	return `"` + exe + `" --hidden`, err
}

// Enabled reports whether Windows starts VView.
func (e Entry) Enabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(e.Name)
	return err == nil && v != ""
}

// Set turns automatic start on or off.
func (e Entry) Set(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(e.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	c, err := command()
	if err != nil {
		return err
	}
	return k.SetStringValue(e.Name, c)
}

// Once starts VView at the next sign-in only, whatever the setting.
func (e Entry) Once(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey+"Once", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(e.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	c, err := command()
	if err != nil {
		return err
	}
	return k.SetStringValue(e.Name, c)
}

// Refresh corrects the entry if the program was moved.
func (e Entry) Refresh() {
	if e.Enabled() {
		e.Set(true)
	}
}
