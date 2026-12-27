// Package setup puts VView in its own folder for one person, with icons on the
// desktop and in the Start menu, and takes it away again. It needs no
// administrator.
package setup

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"vview/internal/about"
)

// Places is where everything goes.
type Places struct {
	Dir     string   // the program
	Links   []string // the icons
	regName string   // in Windows' list of installed programs
}

const listKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\`

// Usual is where VView is installed.
func Usual() (p Places, err error) {
	p.regName = "VView"
	var dirs [3]string
	for i, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_LocalAppData, windows.FOLDERID_Desktop, windows.FOLDERID_Programs} {
		if dirs[i], err = windows.KnownFolderPath(id, 0); err != nil {
			return
		}
	}
	p.Dir = filepath.Join(dirs[0], "Programs", "VView")
	p.Links = []string{filepath.Join(dirs[1], "VView.lnk"), filepath.Join(dirs[2], "VView.lnk")}
	return
}

// Under keeps everything in one folder, away from the real desktop.
func Under(dir string) Places {
	return Places{Dir: filepath.Join(dir, "app"), regName: fmt.Sprintf("VView-%x", sha256.Sum256([]byte(dir)))[:18],
		Links: []string{filepath.Join(dir, "desktop", "VView.lnk"), filepath.Join(dir, "start", "VView.lnk")}}
}

// Exe is the installed program.
func (p Places) Exe() string { return filepath.Join(p.Dir, "vview.exe") }

// Install copies this program into place. Nothing may be running from there.
func (p Places) Install() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.Dir, 0o755); err != nil {
		return err
	}
	size, err := copyTo(self, p.Exe())
	if err != nil {
		return err
	}
	for _, l := range p.Links {
		if err := os.MkdirAll(filepath.Dir(l), 0o755); err != nil {
			return err
		}
		if err := link(l, p.Exe()); err != nil {
			return fmt.Errorf("%s: %w", l, err)
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, listKey+p.regName, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, v := range map[string]string{"DisplayName": "VView", "DisplayVersion": about.Version, "Publisher": "David Le",
		"DisplayIcon": p.Exe(), "InstallLocation": p.Dir, "UninstallString": `"` + p.Exe() + `" --role=remove`} {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	for name, v := range map[string]uint32{"NoModify": 1, "NoRepair": 1, "EstimatedSize": uint32(size >> 10)} {
		if err := k.SetDWordValue(name, v); err != nil {
			return err
		}
	}
	return nil
}

func copyTo(from, to string) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(tmp)
		return 0, err
	}
	for i := 0; ; i++ { // a process that just ended may hold the old file a moment longer
		if err = os.Rename(tmp, to); err == nil {
			return n, nil
		}
		if i == 20 {
			os.Remove(tmp)
			return 0, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Remove takes away what Install made, and nothing else.
func (p Places) Remove() error {
	for _, l := range p.Links {
		if err := os.Remove(l); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, listKey+p.regName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	os.Remove(p.Exe() + ".new")
	if err := os.Remove(p.Exe()); err != nil && !errors.Is(err, os.ErrNotExist) {
		// It is this very process. Windows lets a running program be moved,
		// not deleted, so what is left goes with the other temporary files.
		if err := os.Rename(p.Exe(), filepath.Join(os.TempDir(), fmt.Sprintf("vview-removed-%d.tmp", os.Getpid()))); err != nil {
			return err
		}
	}
	os.Remove(p.Dir) // stays if anything else is in it
	return nil
}
