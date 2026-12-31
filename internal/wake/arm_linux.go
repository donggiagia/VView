package wake

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// NeedsAdmin says whether Arm only works for an administrator. NetworkManager
// asks for a password by itself where it wants one.
const NeedsAdmin = false

func sys(nic *net.Interface, file string) string {
	return filepath.Join("/sys/class/net", nic.Name, file)
}

func wireless(nic *net.Interface) bool {
	_, err := os.Stat(sys(nic, "wireless"))
	return err == nil
}

// Ready says what speaks against this adapter waking the machine, if anything.
func Ready(nic *net.Interface) error {
	if wireless(nic) {
		return ErrWireless
	}
	if b, err := os.ReadFile(sys(nic, "device/power/wakeup")); err == nil && strings.TrimSpace(string(b)) != "enabled" {
		return ErrArm
	}
	return nil
}

// Arm has the adapter listen for magic packets while the machine sleeps, now
// and after every restart.
func Arm(nic *net.Interface) error {
	if wireless(nic) {
		return ErrWireless
	}
	out, err := nmcli("-g", "UUID,DEVICE", "connection", "show", "--active")
	if err != nil {
		return err
	}
	id := connectionOf(out, nic.Name)
	if id == "" {
		return fmt.Errorf("NetworkManager does not look after %s", nic.Name)
	}
	if _, err := nmcli("connection", "modify", id, "802-3-ethernet.wake-on-lan", "magic"); err != nil {
		return err
	}
	if _, err := nmcli("device", "reapply", nic.Name); err != nil || Ready(nic) != nil {
		_, err = nmcli("connection", "up", id) // interrupts the network for a moment
		return err
	}
	return nil
}

// connectionOf finds a device in lines of "uuid:device".
func connectionOf(list, dev string) string {
	for l := range strings.Lines(list) {
		if id, d, _ := strings.Cut(strings.TrimSpace(l), ":"); d == dev {
			return id
		}
	}
	return ""
}

func nmcli(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute) // someone may have to type a password
	defer cancel()
	out, err := exec.CommandContext(ctx, "nmcli", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("nmcli %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
