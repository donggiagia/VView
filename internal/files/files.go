// Package files stores what the other machine sends.
package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxName = 150 // characters; leaves room for the folder in Windows' 260

// CleanName turns a name from another machine into one that cannot leave the
// folder it is put in, name a device or address a hidden stream.
func CleanName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1 // Cf includes the marks that make "exe.txt" read backwards
		case strings.ContainsRune(`<>:"|?*`, r):
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	stem, ext := split(name)
	if r := []rune(stem); len(r) > maxName {
		stem = string(r[:maxName])
	}
	if r := []rune(ext); len(r) > 20 {
		ext = string(r[:20])
	}
	if stem == "" && ext == "" {
		return "file"
	}
	base, _, _ := strings.Cut(strings.ToUpper(stem), ".")
	switch base = strings.TrimSpace(base); base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		stem = "_" + stem
	default:
		if r := []rune(base); len(r) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) &&
			strings.ContainsRune("0123456789¹²³", r[3]) {
			stem = "_" + stem
		}
	}
	return stem + ext
}

func split(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	return strings.TrimSuffix(name, ext), ext
}

// Incoming is a file being received. It gets its real name only once whole.
type Incoming struct {
	f       *os.File
	path    string
	replace bool
}

// Create starts a file that will be at path, making the folder if needed.
// Without replace, a file already there stays and this one gets a number.
func Create(path string, replace bool) (*Incoming, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "~vview-*.part")
	if err != nil {
		return nil, err
	}
	return &Incoming{f: f, path: path, replace: replace}, nil
}

func (in *Incoming) Write(b []byte) (int, error) { return in.f.Write(b) }

// Abort deletes what has arrived.
func (in *Incoming) Abort() {
	in.f.Close()
	os.Remove(in.f.Name())
}

// Commit gives the file its name, or that name with a number if it is taken
// and may not be replaced, and returns the path.
func (in *Incoming) Commit() (string, error) {
	if err := in.f.Close(); err != nil {
		os.Remove(in.f.Name())
		return "", err
	}
	markFromElsewhere(in.f.Name())
	if in.replace {
		if err := os.Rename(in.f.Name(), in.path); err != nil {
			os.Remove(in.f.Name())
			return "", err
		}
		return in.path, nil
	}
	stem, ext := split(filepath.Base(in.path))
	for n := 1; n < 10000; n++ {
		path := in.path
		if n > 1 {
			path = filepath.Join(filepath.Dir(in.path), fmt.Sprintf("%s (%d)%s", stem, n, ext))
		}
		// Taking the name first keeps two transfers from choosing the same.
		hold, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			os.Remove(in.f.Name())
			return "", err
		}
		hold.Close()
		if err := os.Rename(in.f.Name(), path); err != nil {
			os.Remove(path)
			os.Remove(in.f.Name())
			return "", err
		}
		return path, nil
	}
	os.Remove(in.f.Name())
	return "", fs.ErrExist
}
