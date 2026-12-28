package ui

import (
	_ "embed"

	"github.com/godbus/dbus/v5"
)

// Icon is the tray icon.
//
//go:embed tray.png
var Icon []byte

// IconLive is the tray icon while someone controls this machine.
//
//go:embed tray-live.png
var IconLive []byte

// Notify shows a notification.
func Notify(title, text string) error {
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.Notify", 0,
		"VView", uint32(0), "vview", title, text, []string{}, map[string]dbus.Variant{"desktop-entry": dbus.MakeVariant("vview")}, int32(-1)).Err
}
