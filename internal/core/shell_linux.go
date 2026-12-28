package core

import (
	"errors"
	"net/url"
	"os/exec"
	"path/filepath"

	"github.com/godbus/dbus/v5"
)

func start(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

// openBrowser opens an https address in the user's browser.
func openBrowser(u string) error { return start("xdg-open", u) }

// reveal shows a received file in the file manager.
func reveal(path string) error {
	if path == "" {
		return errors.New("Không mở được thư mục nhận file")
	}
	if c, err := dbus.ConnectSessionBus(); err == nil {
		defer c.Close()
		u := url.URL{Scheme: "file", Path: path}
		if c.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1").
			Call("org.freedesktop.FileManager1.ShowItems", 0, []string{u.String()}, "").Err == nil {
			return nil
		}
	}
	return start("xdg-open", filepath.Dir(path))
}
