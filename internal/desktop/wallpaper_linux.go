// Package desktop is about the desktop itself: its background picture.
package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Each desktop keeps its own settings, reached through its own program. For
// Xfce there is one per monitor and workspace; 0 means no picture.

const (
	xfce  = "xfconf-query"
	gnome = "gsettings"
)

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func kind() string {
	d := strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP"))
	switch {
	case strings.Contains(d, "XFCE"):
		return xfce
	case strings.Contains(d, "GNOME"):
		return gnome
	}
	return ""
}

// styles are the settings that say how the picture is shown.
func styles() (map[string]string, error) {
	switch kind() {
	case xfce:
		out, err := run(xfce, "-c", "xfce4-desktop", "-l")
		if err != nil {
			return nil, err
		}
		all := map[string]string{}
		for _, p := range strings.Fields(out) {
			if strings.HasPrefix(p, "/backdrop/") && strings.HasSuffix(p, "/image-style") {
				if all[p], err = run(xfce, "-c", "xfce4-desktop", "-p", p); err != nil {
					return nil, err
				}
			}
		}
		return all, nil
	case gnome:
		v, err := run(gnome, "get", "org.gnome.desktop.background", "picture-options")
		return map[string]string{"picture-options": strings.Trim(v, "'")}, err
	}
	return nil, nil
}

func setStyle(name, value string) error {
	var err error
	if kind() == xfce {
		_, err = run(xfce, "-c", "xfce4-desktop", "-p", name, "-s", value)
	} else {
		_, err = run(gnome, "set", "org.gnome.desktop.background", name, value)
	}
	return err
}

func none(v string) bool { return v == "0" || v == "none" }

// Wallpaper says whether the desktop shows its background picture.
func Wallpaper() (on bool, err error) {
	all, err := styles()
	for _, v := range all {
		on = on || !none(v)
	}
	return on, err
}

// ShowWallpaper switches the background picture off, or on again the way it
// was. That is kept in the file saved meanwhile.
func ShowWallpaper(on bool, saved string) error {
	if !on {
		all, err := styles()
		if err != nil {
			return err
		}
		b, _ := json.Marshal(all)
		if err := os.WriteFile(saved, b, 0o600); err != nil {
			return err
		}
		for p, v := range all {
			if !none(v) {
				err = errors.Join(err, setStyle(p, map[string]string{xfce: "0", gnome: "none"}[kind()]))
			}
		}
		return err
	}
	b, err := os.ReadFile(saved)
	if err != nil {
		return err
	}
	var all map[string]string
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for p, v := range all {
		if !none(v) {
			err = errors.Join(err, setStyle(p, v))
		}
	}
	if err == nil {
		os.Remove(saved)
	}
	return err
}
