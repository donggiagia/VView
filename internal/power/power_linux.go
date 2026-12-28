package power

import (
	"errors"
	"log"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// ErrRefused is shown to the person who asked.
var ErrRefused = errors.New("Máy kia không cho khởi động lại")

// Allowed says whether this person may restart the machine without a
// password, as someone sitting at it usually may.
func Allowed() error {
	c, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer c.Close()
	var can string
	if err := c.Object("org.freedesktop.login1", "/org/freedesktop/login1").Call("org.freedesktop.login1.Manager.CanReboot", 0).Store(&can); err != nil {
		return err
	}
	if can != "yes" {
		return errors.New("the system answers " + can)
	}
	return nil
}

// Restart restarts the machine after Delay. Without force the desktop is
// asked to do it, which lets programs holding unsaved work object.
func Restart(force bool) error {
	if err := Allowed(); err != nil {
		log.Printf("restart: %v", err)
		return ErrRefused
	}
	time.AfterFunc(Delay*time.Second, func() {
		if !force {
			for _, c := range []string{"xfce4-session-logout --reboot", "gnome-session-quit --reboot --no-prompt"} {
				f := strings.Fields(c)
				if _, err := exec.LookPath(f[0]); err == nil && exec.Command(f[0], f[1:]...).Run() == nil {
					return
				}
			}
		}
		if out, err := exec.Command("systemctl", "reboot").CombinedOutput(); err != nil {
			log.Printf("restart: %v: %s", err, out)
		}
	})
	return nil
}
