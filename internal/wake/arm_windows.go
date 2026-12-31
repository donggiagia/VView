package wake

import (
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// NeedsAdmin says whether Arm only works for an administrator.
const NeedsAdmin = true

func wireless(nic *net.Interface) bool {
	size := uint32(16 << 10)
	for range 4 {
		b := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&b[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, 0, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return false
		}
		for a := first; a != nil; a = a.Next {
			if int(a.IfIndex) == nic.Index {
				return a.IfType == windows.IF_TYPE_IEEE80211
			}
		}
		return false
	}
	return false
}

// Ready says what speaks against this adapter waking the machine, if anything.
func Ready(nic *net.Interface) error {
	if wireless(nic) {
		return ErrWireless
	}
	return nil
}

// Arm has the adapter listen for magic packets while the machine sleeps, now
// and after every restart. It interrupts the network for a moment.
func Arm(nic *net.Interface) error {
	if wireless(nic) {
		return ErrWireless
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(dir, `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", fmt.Sprintf(
		`$ErrorActionPreference='Stop'; $a = Get-NetAdapter -InterfaceIndex %d; `+
			`Set-NetAdapterPowerManagement -Name $a.Name -WakeOnMagicPacket Enabled; `+
			`& "$env:SystemRoot\System32\powercfg.exe" /deviceenablewake $a.InterfaceDescription; exit $LASTEXITCODE`, nic.Index))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
