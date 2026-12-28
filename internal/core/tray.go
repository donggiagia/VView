package core

import (
	"log"

	"fyne.io/systray"

	"vview/internal/about"
	"vview/internal/i18n"
	"vview/internal/proto"
	"vview/internal/ui"
)

// tray is VView's icon in the notification area. While someone controls this
// machine it is what says so, and where they can be sent away.
type tray struct {
	labels []func() // put the menu into the current language
	live   []*systray.MenuItem
}

func (c *core) runTray() {
	systray.SetOnTapped(func() { c.openMain("") })
	item := func(key string) *systray.MenuItem {
		m := systray.AddMenuItem(i18n.T(key), "")
		c.tray.labels = append(c.tray.labels, func() { m.SetTitle(i18n.T(key)) })
		return m
	}
	c.mu.Lock()
	off := item("Ngắt điều khiển từ xa")
	chat := item("Chat và gửi file")
	c.tray.live = []*systray.MenuItem{off, chat}
	open := item("Mở VView")
	ab := item("Giới thiệu")
	systray.AddSeparator()
	quit := item("Thoát")
	c.mu.Unlock()
	c.dressTray()
	for {
		select {
		case <-off.ClickedCh:
			c.host.Disconnect()
		case <-chat.ClickedCh:
			c.openChat(false)
		case <-open.ClickedCh:
			c.openMain("")
		case <-ab.ClickedCh:
			c.openMain("about")
		case <-quit.ClickedCh:
			c.askQuit()
		}
	}
}

// dressTray has the icon show the present state in the present language.
func (c *core) dressTray() {
	id := c.host.Active()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tray.live == nil {
		return // runTray will do it
	}
	for _, f := range c.tray.labels {
		f()
	}
	for _, m := range c.tray.live { // after the labels, which bring hidden items back
		if id == "" {
			m.Hide()
		} else {
			m.Show()
		}
	}
	if id == "" {
		systray.SetIcon(ui.Icon)
		systray.SetTooltip("VView " + about.Version)
	} else {
		systray.SetIcon(ui.IconLive)
		systray.SetTooltip(i18n.T("Đang được điều khiển từ xa: {0}", proto.FormatID(id)))
	}
}

// controlled is called when someone takes control, or with "" when it ends.
func (c *core) controlled(id string) {
	c.dressTray()
	c.wall.away(id != "")
	if id == "" {
		return
	}
	// The main window would be in the way of whoever is working here now.
	c.mu.Lock()
	c.win.tell("quit")
	c.mu.Unlock()
	text := i18n.T("Đang được điều khiển từ xa: {0}", proto.FormatID(id))
	if email := c.host.Who(); email != "" {
		text = i18n.T("{1} (máy {0}) đang điều khiển máy này", proto.FormatID(id), email)
	}
	if err := ui.Notify(text, i18n.T("Bấm chuột phải vào biểu tượng VView ở khay để ngắt hoặc chat")); err != nil {
		log.Printf("notification: %v", err)
	}
}
