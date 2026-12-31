package power

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

const why = "VView"

// StayAwake keeps the machine from going to sleep by itself until the returned
// function is called. People can still send it to sleep. Desktops differ in
// whom they listen to, so everyone is asked; they all forget it when the
// connection, or the file, is closed.
func StayAwake() (release func()) {
	var undo []func()
	asked := []string{}
	if c, err := dbus.ConnectSessionBus(); err == nil {
		undo = append(undo, func() { c.Close() })
		var cookie uint32
		if c.Object("org.freedesktop.PowerManagement", "/org/freedesktop/PowerManagement/Inhibit").
			Call("org.freedesktop.PowerManagement.Inhibit.Inhibit", 0, why, why).Store(&cookie) == nil {
			asked = append(asked, "power manager")
		}
		const suspend = uint32(4)
		if c.Object("org.gnome.SessionManager", "/org/gnome/SessionManager").
			Call("org.gnome.SessionManager.Inhibit", 0, why, uint32(0), why, suspend).Store(&cookie) == nil {
			asked = append(asked, "session")
		}
	}
	if c, err := dbus.ConnectSystemBus(); err == nil {
		var fd dbus.UnixFD
		if c.Object("org.freedesktop.login1", "/org/freedesktop/login1").
			Call("org.freedesktop.login1.Manager.Inhibit", 0, "idle", why, why, "block").Store(&fd) == nil {
			f := os.NewFile(uintptr(fd), "inhibit")
			undo = append(undo, func() { f.Close() })
			asked = append(asked, "logind")
		}
		c.Close()
	}
	log.Printf("staying awake, by way of: %s", strings.Join(asked, ", "))
	return func() {
		for _, f := range undo {
			f()
		}
		log.Print("may sleep again")
	}
}

// Working says whether a GitHub Actions runner is in the middle of a job.
func Working() bool {
	list, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, p := range list {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == "Runner.Worker" {
			return true
		}
	}
	return false
}
