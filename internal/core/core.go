// Package core is the long-running part of VView: identity, server
// connection, screen sharing, tray icon and the API behind the windows.
package core

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"vview/internal/about"
	"vview/internal/audio"
	"vview/internal/autostart"
	"vview/internal/clip"
	"vview/internal/i18n"
	"vview/internal/input"
	"vview/internal/power"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/report"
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
	Leave     <-chan struct{} // go, as if ended from outside: the password stays
	Left      func()          // called right before VView ends on purpose; may be nil
}

type core struct {
	opt    Options
	store  *secret.Store
	host   *session.Host
	local  *ui.Local
	tray   tray
	marker string // exists while the main window is open

	mu      sync.Mutex
	online  bool
	redial  context.CancelFunc
	win     *child
	viewers map[*child]bool
	show    string // dialog the main window should open
	talk    talk
	account account
	link    link
	wall    *wall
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
	s := st.Settings()
	if s.Server == "" {
		s.Server = about.DefaultServer
	}
	if s.Lang == "" {
		if s.Lang = i18n.Detect(); st.ID() != "" {
			s.Lang = "vi" // in use since before there was a choice
		}
	}
	if s != st.Settings() {
		st.SetSettings(s)
	}
	i18n.Set(s.Lang)
	autostart.Default.Refresh()
	autostart.Default.Once(false) // it has done its work
	c := &core{opt: opt, store: st, viewers: map[*child]bool{}, marker: filepath.Join(opt.Dir, "window.open"), link: link{changed: make(chan struct{}, 1)}}
	if c.local, err = ui.NewLocal(); err != nil {
		return err
	}
	c.wall = newWall(opt.Dir)
	go c.wall.settle() // in case it was off when VView crashed
	c.api()
	c.talkAPI()
	c.host = session.NewHost(session.HostOptions{
		Password:  func() string { p, _ := st.Password(); return p },
		NewScreen: screen.New,
		Input:     input.System(),
		Clip:      clip.System(),
		Audio:     audio.Capture,
		Restart: func(force bool) error {
			c.wall.restore() // Windows gives no time for it later
			return restart(force)
		},
		Wake:   st.Wake,
		OnItem: c.said,
		Save: func(ctx context.Context, it session.Item) session.Answer {
			from := proto.FormatID(c.host.Active())
			if email := c.host.Who(); email != "" {
				from += " (" + email + ")"
			}
			return askSave(ctx, opt.Dir, from, it)
		},
		OnChange: func(id string) {
			c.talkChanged(id)
			c.linkChanged()
			c.controlled(id)
		},
	})
	log.Printf("VView %s starts, hidden %v, after a crash %v", about.Version, opt.Hidden, opt.Restarted)
	go report.Watch()
	go c.dialLoop()
	go c.linkLoop()
	go c.stayAwake()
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
	go func() {
		if _, ok := <-opt.Leave; ok {
			c.leave()
		}
	}()
	runTray(c.runTray)
	select {} // leave has more to do than taking the icon away
}

func runTray(ready func()) {
	defer func() {
		if e := recover(); e != nil { // on Linux without a session bus
			log.Printf("tray: %v", e)
		}
	}()
	systray.Run(ready, nil)
}

// setLang changes the language of everything on screen at once.
func (c *core) setLang(code string) {
	i18n.Set(code)
	c.linkChanged()
	c.dressTray()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.talk.v++
	for v := range c.viewers {
		v.tell("lang " + code)
	}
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
	c.leave()
}

// leave ends VView until someone starts it again.
func (c *core) leave() {
	c.linkQuit()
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
	back := make(chan struct{})
	go func() { c.wall.restore(); close(back) }()
	time.Sleep(300 * time.Millisecond) // let the tray icon disappear
	select {
	case <-back:
	case <-time.After(3 * time.Second): // done at the next start then
	}
	if c.opt.Left != nil {
		c.opt.Left()
	}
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
			go c.learnAccount(ctx)
			log.Printf("online as %s", cl.ID)
			began := time.Now()
			c.host.Serve(ctx, cl)
			why := cl.Why()
			cl.Close()
			c.setOnline(false)
			log.Printf("server connection ended after %v: %v", time.Since(began).Round(time.Second), why)
		} else if ctx.Err() == nil {
			log.Printf("server: %v", err)
		}
		select {
		case <-ctx.Done(): // settings changed: retry at once
			wait = time.Second
		case <-time.After(wait):
			wait = min(wait*2, 10*time.Second)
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
	k, err := spawn("window", windowInit{Dir: c.opt.Dir, Lang: i18n.Current(), Window: ui.WindowOptions{Title: "VView " + about.Version, URL: c.local.URL("main.html"),
		W: 860, H: 480, Fixed: true, ToTray: true}})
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
	Server    string   `json:"server"` // which kind, see serverKind; never the address
	Autostart bool     `json:"autostart"`
	Restart   bool     `json:"restart"`
	Active    string   `json:"active"`
	Who       string   `json:"who"`
	Peers     []string `json:"peers"`
	Version   string   `json:"version"`
	Copyright string   `json:"copyright"`
	Sites     []string `json:"sites"`
	Show      string   `json:"show,omitempty"`
	Lang      string   `json:"lang"`
	Account   account  `json:"account"`
	Service   link     `json:"service"`
	OS        string   `json:"os"`
	Wake      bool     `json:"wake"` // may be woken from afar
}

// serverKind tells the one VView comes with ("vview") from one entered by hand
// ("own"), or that there is none. The address itself is not shown to anyone.
func serverKind(server string) string {
	if server == "" {
		return ""
	}
	a, err := relay.ServerURL(server)
	b, err2 := relay.ServerURL(about.DefaultServer)
	if err == nil && err2 == nil && strings.EqualFold(a, b) {
		return "vview"
	}
	return "own"
}

func (c *core) state() state {
	s := c.store.Settings()
	pw, def := c.store.Password()
	c.mu.Lock()
	defer c.mu.Unlock()
	st := state{ID: c.store.ID(), Password: pw, IsDefault: def, Online: c.online, Server: serverKind(s.Server),
		Autostart: autostart.Default.Enabled(), Restart: s.RestartOnCrash, Active: c.host.Active(), Who: c.host.Who(), Account: c.account, Service: c.link,
		Peers: c.store.Peers(), Version: about.Version, Copyright: about.Copyright, Sites: about.Sites[:], Show: c.show, Lang: i18n.Current(), OS: runtime.GOOS, Wake: c.store.Wake() != ""}
	c.show = ""
	return st
}

func (c *core) api() {
	reply := func(err error) (any, error) {
		if err != nil {
			return nil, err
		}
		c.linkChanged()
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
		Server, Lang       *string
	}) (any, error) {
		if in.Autostart != nil {
			if err := autostart.Default.Set(*in.Autostart); err != nil {
				return nil, errors.New("Máy này không cho lưu lựa chọn đó")
			}
		}
		s := c.store.Settings()
		if in.Restart != nil {
			s.RestartOnCrash = *in.Restart
		}
		if in.Server != nil {
			if strings.TrimSpace(*in.Server) == "" {
				*in.Server = about.DefaultServer // back to the one VView comes with
			}
			if _, err := relay.ServerURL(*in.Server); err != nil {
				return nil, err
			}
			if s.Server != *in.Server {
				c.cancelSignIn()
				c.mu.Lock()
				c.account = account{}
				c.mu.Unlock()
			}
			s.Server = *in.Server
		}
		if in.Lang != nil && i18n.Known(*in.Lang) {
			s.Lang = *in.Lang
		}
		if err := c.store.SetSettings(s); err != nil {
			return nil, err
		}
		if s.Lang != i18n.Current() {
			c.setLang(s.Lang)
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
	ui.JSON(c.local, "/api/report", func(struct{}) (any, error) { return c.saveReport() })
	ui.JSON(c.local, "/api/connect", c.connect)
	ui.JSON(c.local, "/api/site", func(in struct{ N int }) (any, error) {
		if in.N < 0 || in.N >= len(about.Sites) {
			return nil, errors.New("Yêu cầu không hợp lệ")
		}
		return nil, openBrowser("https://" + about.Sites[in.N])
	})
	ui.JSON(c.local, "/api/service", func(in struct{ Install bool }) (any, error) { return reply(c.secureScreens(in.Install)) })
	ui.JSON(c.local, "/api/wake", c.wakeAPI)
	ui.JSON(c.local, "/api/signin", func(in struct{ How, Email string }) (any, error) { return reply(c.signIn(in.How, in.Email)) })
	ui.JSON(c.local, "/api/code", func(in struct{ Code string }) (any, error) { return reply(c.enterCode(in.Code)) })
	ui.JSON(c.local, "/api/signout", func(struct{}) (any, error) { return reply(c.signOut()) })
	ui.JSON(c.local, "/api/signin-cancel", func(struct{}) (any, error) { c.cancelSignIn(); return reply(nil) })
	ui.JSON(c.local, "/api/forget", func(in struct{ ID string }) (any, error) { return reply(c.store.ForgetPeer(in.ID)) })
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
	c.mu.Lock()
	need := c.account.Need && c.account.Email == ""
	c.mu.Unlock()
	if need {
		return nil, session.ErrSignIn
	}
	k, err := spawn("viewer", viewerInit{Server: server, Key: c.store.Key(), Target: id, Password: in.Password, Wake: c.store.PeerWake(id), Dir: c.opt.Dir, Lang: i18n.Current()})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.viewers[k] = true
	c.mu.Unlock()
	go func() {
		for key := range k.wakes {
			if !in.Remember {
				continue
			}
			if err := c.store.SetPeerWake(id, key); err != nil {
				log.Printf("save: %v", err)
			}
		}
	}()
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
		again := len(c.account.Methods) > 0
		c.mu.Unlock()
		if again { // the server may have ended the sign-in
			c.learnAccount(context.Background())
		}
	}()
	return nil, nil
}
