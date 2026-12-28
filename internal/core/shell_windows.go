package core

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func openBrowser(u string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	p, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, p, nil, nil, windows.SW_SHOWNORMAL)
}

// reveal shows a received file in Explorer.
func reveal(path string) error {
	if path == "" {
		return errors.New("Không mở được thư mục nhận file")
	}
	c := exec.Command("explorer.exe")
	// Explorer wants its quotes in a place Go would not put them. A path
	// cannot contain any.
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}
