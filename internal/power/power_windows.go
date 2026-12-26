// Package power restarts Windows.
package power

import (
	"errors"
	"log"

	"golang.org/x/sys/windows"

	"vview/internal/i18n"
)

// Delay is how many seconds people at the machine are warned ahead.
const Delay = 5

// ErrRefused is shown to the person who asked.
var ErrRefused = errors.New("Windows trên máy kia không cho khởi động lại")

func allow() error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	name, _ := windows.UTF16PtrFromString("SeShutdownPrivilege")
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	if err := windows.LookupPrivilegeValue(nil, name, &p.Privileges[0].Luid); err != nil {
		return err
	}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	return windows.AdjustTokenPrivileges(tok, false, &p, 0, nil, nil)
}

// Restart restarts Windows after Delay. Without force, a program holding
// unsaved work can stop it.
func Restart(force bool) error {
	if err := allow(); err != nil {
		log.Printf("restart: %v", err)
		return ErrRefused
	}
	text, _ := windows.UTF16PtrFromString(i18n.T("Người đang điều khiển từ xa bằng VView yêu cầu khởi động lại máy này."))
	if err := windows.InitiateSystemShutdownEx(nil, text, Delay, force, true,
		windows.SHTDN_REASON_MAJOR_OTHER|windows.SHTDN_REASON_FLAG_PLANNED); err != nil {
		log.Printf("restart: %v", err)
		return ErrRefused
	}
	return nil
}
