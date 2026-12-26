// Package core is the long-running part of VView: identity, server
// connection, screen sharing, tray icon and the API behind the windows.
package core

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/systray"

	"vview/internal/about"
	"vview/internal/audio"
	"vview/internal/autostart"
	"vview/internal/clip"
	"vview/internal/input"
	"vview/internal/power"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/secret"
	"vview/internal/session"
	"vview/internal/ui"
)

// Options configures Run.
type Options struct {
	Dir       string
	Hidden    bool            // start in the tray only
	Restarted bool            // started again after a crash
	ShowEvent <-chan struct{} // another launch asks for the window
}

type core struct {
	opt    Options
	store  *secret.Store
	host   *session.Host
	local  *ui.Local
	banner *ui.Banner
	marker string // exists while the main window is open

	mu      sync.Mutex
	online  bool
	redial  context.CancelFunc
	win     *child
	viewers map[*child]bool
	show    string // dialog the main window should open
	talk    talk
}

// Run works until the user quits. It must be called on the main thread.
func Run(opt Options) error {
	st, err := secret.Open(opt.Dir)
	if err != nil {
		return err
	}
	if !opt.Restarted {
		if err := st.OnStart(); err != nil {
			return err
		}
	}
	if s := st.Settings(); s.Server == "" && about.DefaultServer != "" {
		s.Server = about.DefaultServer
		st.SetSettings(s)
	}
	autostart.Default.Refresh()
	c := &core{opt: opt, store: st, viewers: map[*child]bool{}, marker: filepath.Join(opt.Dir, "window.open")}
	if c.local, err = ui.NewLocal(); err != nil {
		return err
	}
	c.api()
	c.talkAPI()
	c.banner = ui.NewBanner(func() { c.host.Disconnect() }, func() { c.openChat(false) })
	c.host = session.NewHost(session.HostOptions{
		Password:  func() string { p, _ := st.Password(); return p },
		NewScreen: screen.NewGDI,
		Input:     input.System(),
		Clip:      clip.System(),
		Audio:     audio.Capture,
		Restart:   restart,
		OnItem:    c.said,
		OnChange: func(id string) {
			c.talkChanged(id)
			if id == "" {
				c.banner.Hide()
			} else {
				c.banner.Show("Đang được điều khiển từ xa: " + proto.FormatID(id))
			}
		},
	})
	go c.dialLoop()
	_, err = os.Stat(c.marker)
	if !opt.Hidden || (opt.Restarted && err == nil) {
		c.openMain("")
	} else {
		os.Remove(c.marker)
	}
	go func() {
		for range opt.ShowEvent {
			c.openMain("")
		}
	}()
	systray.Run(c.tray, nil)
	return nil
}

// restart restarts Windows and has VView come back once someone signs in,
// even if it does not normally start by itself.
func restart(force bool) error {
	if err := autostart.Default.Once(true); err != nil {
		log.Printf("start after the restart: %v", err)
	}
	err := power.Restart(force)
	if err != nil {
		autostart.Default.Once(false)
	}
	return err
}

func (c *core) tray() {
	systray.SetIcon(ui.Icon)
	systray.SetTooltip("VView")
	systray.SetOnTapped(func() { c.openMain("") })
	open := systray.AddMenuItem("Mở VView", "")
	ab := systray.AddMenuItem("Giới thiệu", "")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Thoát", "")
	for {
		select {
		case <-open.ClickedCh:
			c.openMain("")
		case <-ab.ClickedCh:
			c.openMain("about")
		case <-quit.ClickedCh:
			c.askQuit()
		}
	}
}

// askQuit has the main window ask first: the menu is easy to hit by mistake,
// and nobody can reach this machine once VView is closed.
func (c *core) askQuit() {
	if !ui.HasWebView() {
		c.quit()
	}
	c.mu.Lock()
	open := c.win.alive()
	c.mu.Unlock()
	if open {
		c.openMain("quit")
	} else {
		c.openMain("quit-only") // put the window away again after a no
	}
}

func (c *core) quit() {
	log.Print("quit by the user")
	if err := c.store.MarkCleanExit(); err != nil {
		log.Printf("save: %v", err)
	}
	c.host.Disconnect()
	c.mu.Lock()
	kids := []*child{c.win, c.talk.win}
	for v := range c.viewers {
		kids = append(kids, v)
	}
	c.mu.Unlock()
	for _, k := range kids {
		k.tell("quit")
	}
	os.Remove(c.marker)
	systray.Quit()
	time.Sleep(300 * time.Millisecond) // let the tray icon disappear
	os.Exit(0)
}

// dialLoop stays connected to the server for as long as the app runs.
func (c *core) dialLoop() {
	wait := time.Second
	for {
		ctx, cancel := context.WithCancel(context.Background())
		c.mu.Lock()
		c.redial = cancel
		c.mu.Unlock()
		server := c.store.Settings().Server
		if server == "" {
			<-ctx.Done() // until an address is entered
			continue
		}
		cl, err := relay.Dial(ctx, server, c.store.Key(), proto.RoleHost)
		if err == nil {
			wait = time.Second
			if err := c.store.SetID(cl.ID); err != nil {
				log.Printf("save ID: %v", err)
			}
			c.setOnline(true)
			log.Printf("online as %s", cl.ID)
			c.host.Serve(ctx, cl)
			cl.Close()
			c.setOnline(false)
			log.Print("server connection ended")
		} else if ctx.Err() == nil {
			log.Printf("server: %v", err)
		}
		select {
		case <-ctx.Done(): // settings changed: retry at once
			wait = time.Second
		case <-time.After(wait):
			wait = min(wait*2, 30*time.Second)
		}
		cancel()
	}
}

func (c *core) setOnline(v bool) { c.mu.Lock(); c.online = v; c.mu.Unlock() }

func (c *core) openMain(dialog string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.show = dialog
	if c.win.alive() {
		c.win.tell("show")
		return
	}
	k, err := spawn("window", windowInit{Dir: c.opt.Dir, Window: ui.WindowOptions{Title: "VView", URL: c.local.URL("main.html"),
		W: 860, H: 430, Fixed: true, ToTray: true}})
	if err != nil {
		log.Printf("window: %v", err)
		return
	}
	c.win = k
	os.WriteFile(c.marker, nil, 0o600)
	go func() {
		<-k.done
		os.Remove(c.marker)
	}()
}

type state struct {
	ID        string   `json:"id"`
	Password  string   `json:"password"`
	IsDefault bool     `json:"isDefault"`
	Online    bool     `json:"online"`
	Server    string   `json:"server"`
	Autostart bool     `json:"autostart"`
	Restart   bool     `json:"restart"`
	Active    string   `json:"active"`
	Peers     []string `json:"peers"`
	Version   string   `json:"version"`
	Copyright string   `json:"copyright"`
	Show      string   `json:"show,omitempty"`
}

func (c *core) state() state {
	s := c.store.Settings()
	pw, def := c.store.Password()
	c.mu.Lock()
	defer c.mu.Unlock()
	st := state{ID: c.store.ID(), Password: pw, IsDefault: def, Online: c.online, Server: s.Server,
		Autostart: autostart.Default.Enabled(), Restart: s.RestartOnCrash, Active: c.host.Active(),
		Peers: c.store.Peers(), Version: about.Version, Copyright: about.Copyright, Show: c.show}
	c.show = ""
	return st
}

func (c *core) api() {
	reply := func(err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return c.state(), nil
	}
	ui.JSON(c.local, "/api/state", func(struct{}) (any, error) { return c.state(), nil })
	ui.JSON(c.local, "/api/password", func(in struct{ Action, Value string }) (any, error) {
		switch in.Action {
		case "set":
			return reply(c.store.SetDefault(in.Value))
		case "clear":
			return reply(c.store.ClearDefault())
		case "regen":
			return reply(c.store.Regenerate())
		}
		return nil, errors.New("Yêu cầu không hợp lệ")
	})
	ui.JSON(c.local, "/api/settings", func(in struct {
		Autostart, Restart *bool
		Server             *string
	}) (any, error) {
		if in.Autostart != nil {
			if err := autostart.Default.Set(*in.Autostart); err != nil {
				return nil, errors.New("Windows không cho lưu lựa chọn này")
			}
		}
		s := c.store.Settings()
		if in.Restart != nil {
			s.RestartOnCrash = *in.Restart
		}
		if in.Server != nil {
			if _, err := relay.ServerURL(*in.Server); err != nil {
				return nil, err
			}
			s.Server = *in.Server
		}
		if err := c.store.SetSettings(s); err != nil {
			return nil, err
		}
		if in.Server != nil {
			c.mu.Lock()
			c.redial()
			c.mu.Unlock()
		}
		return reply(nil)
	})
	ui.JSON(c.local, "/api/disconnect", func(struct{}) (any, error) {
		c.host.Disconnect()
		return reply(nil)
	})
	ui.JSON(c.local, "/api/hide", func(struct{}) (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.win.tell("quit") // the tray icon stays, and so does everything else
		return nil, nil
	})
	ui.JSON(c.local, "/api/quit", func(struct{}) (any, error) { go c.quit(); return nil, nil })
	ui.JSON(c.local, "/api/copy", func(in struct{ Text string }) (any, error) {
		return nil, clip.System().Set(in.Text)
	})
	ui.JSON(c.local, "/api/connect", c.connect)
}

func (c *core) connect(in struct {
	ID, Password string
	Remember     bool
}) (any, error) {
	id, err := proto.ParseID(in.ID)
	if err != nil {
		return nil, err
	}
	server := c.store.Settings().Server
	switch {
	case server == "":
		return nil, errors.New("Chưa có địa chỉ máy chủ. Bấm Máy chủ ở góc dưới để nhập")
	case id == c.store.ID():
		return nil, errors.New("Đây là ID của chính máy này")
	}
	if in.Password == "" {
		if in.Password, _ = c.store.Peer(id); in.Password == "" {
			return nil, errors.New("Nhập mật khẩu của máy kia")
		}
	}
	k, err := spawn("viewer", viewerInit{Server: server, Key: c.store.Key(), Target: id, Password: in.Password, Dir: c.opt.Dir})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.viewers[k] = true
	c.mu.Unlock()
	go func() {
		for pw := range k.lines { // the viewer reports a password that worked
			var err error
			if in.Remember {
				err = c.store.RememberPeer(id, pw)
			} else {
				err = c.store.ForgetPeer(id)
			}
			if err != nil {
				log.Printf("save: %v", err)
			}
		}
		<-k.done
		c.mu.Lock()
		delete(c.viewers, k)
		c.mu.Unlock()
	}()
	return nil, nil
}
