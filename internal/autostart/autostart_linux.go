package autostart

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// An Entry is a file in the user's autostart folder, which every desktop
// reads.

func (e Entry) path(once bool) (string, error) {
	d, err := os.UserConfigDir()
	if once {
		return filepath.Join(d, "autostart", e.Name+"-once.desktop"), err
	}
	return filepath.Join(d, "autostart", e.Name+".desktop"), err
}

// Enabled reports whether VView starts by itself.
func (e Entry) Enabled() bool {
	p, err := e.path(false)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func (e Entry) write(once, on bool) error {
	p, err := e.path(once)
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte("[Desktop Entry]\nType=Application\nName=VView\nIcon=vview\nExec="+quoteExec(exe)+
		" --hidden\nTryExec="+exe+"\nX-GNOME-Autostart-enabled=true\n"), 0o644)
}

// Set turns automatic start on or off.
func (e Entry) Set(on bool) error { return e.write(false, on) }

// Once starts VView at the next sign-in only, whatever the setting. VView
// takes this back when it starts.
func (e Entry) Once(on bool) error { return e.write(true, on) }
