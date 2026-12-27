package core

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"vview/internal/clip"
	"vview/internal/i18n"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/session"
	"vview/internal/ui"
)

type windowInit struct {
	Dir, Lang string
	Window    ui.WindowOptions
}

type viewerInit struct {
	Server, Target, Password, Dir, Lang string
	Key                                 ed25519.PrivateKey
}

func webDir(dir string) string { return filepath.Join(dir, "webview") }

// follow obeys the core: "show", "raise", "tuck", "untuck", "ended", "quit" and
// "lang xx". gone runs when the core dies.
func follow(in *bufio.Reader, w *ui.Window, gone, lang func()) {
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			gone()
			return
		}
		if code, ok := strings.CutPrefix(line, "lang "); ok {
			i18n.Set(strings.TrimSpace(code))
			lang()
		}
		switch line {
		case "show\n":
			w.Show()
		case "raise\n":
			w.Raise()
		case "tuck\n":
			w.Tuck(true)
		case "untuck\n":
			w.Tuck(false)
		case "ended\n":
			w.CloseTucked()
		case "quit\n":
			w.Close()
		}
	}
}

// RunWindow is the process of the main window or the chat window.
func RunWindow() error {
	in := bufio.NewReader(os.Stdin)
	var i windowInit
	if err := readInit(in, &i); err != nil {
		return err
	}
	i18n.Set(i.Lang)
	i.Window.DataDir = webDir(i.Dir)
	w, err := ui.NewWindow(i.Window)
	if err != nil {
		return err
	}
	if !i.Window.Quiet {
		w.Show()
	}
	go follow(in, w, w.Close, func() {}) // without the core this window shows nothing useful
	w.Run()
	return nil
}

func readInit(in *bufio.Reader, v any) error {
	b, err := in.ReadBytes('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

const (
	// reconnectFor is how long a dropped session keeps trying to come back.
	reconnectFor = 30 * time.Second
	// rebootFor is the same when the other machine is restarting, and
	// rebootPause spaces the tries so that the server does not object.
	rebootFor   = 15 * time.Minute
	rebootPause = 5 * time.Second
)

type viewer struct {
	viewerInit
	page  *websocket.Conn
	ctx   context.Context
	retry chan string
	close func()
	// window changes how the window fills the screen.
	window func(mode string)

	mu     sync.Mutex
	live   *session.Both
	reboot bool             // the other machine is restarting
	asked  time.Time        // when the page was told to ask about closing
	files  map[int64]string // received, by item
}

// RunViewer is the process of one remote-control window.
func RunViewer() error {
	in := bufio.NewReader(os.Stdin)
	v := &viewer{retry: make(chan string, 1), files: map[int64]string{}}
	if err := readInit(in, &v.viewerInit); err != nil {
		return err
	}
	i18n.Set(v.Lang)
	l, err := ui.NewLocal()
	if err != nil {
		return err
	}
	var once sync.Once
	l.Handle("/ws/view", func(rw http.ResponseWriter, r *http.Request) {
		once.Do(func() { v.serve(rw, r) })
	})
	ui.Upload(l, "/api/upload", func(ctx context.Context, name string, size int64, r io.Reader) error {
		s := v.session()
		if s == nil {
			return session.ErrNoSession
		}
		return s.SendFile(ctx, name, size, r)
	})
	w, err := ui.NewWindow(ui.WindowOptions{Title: "VView " + proto.FormatID(v.Target), URL: l.URL("viewer.html"),
		DataDir: webDir(v.Dir), W: 1180, H: 760})
	if err != nil {
		return err
	}
	v.close, v.window = w.Close, w.SetMode
	w.OnClose(v.askClose)
	// A restarting core must not end this session.
	go follow(in, w, func() {}, func() { v.tell(session.Ctl{T: "lang", S: i18n.Current()}) })
	w.Run()
	if s := v.session(); s != nil {
		s.Close()
	}
	return nil
}

// askClose has the page ask before a live session is ended. Closing again
// after a moment without an answer goes through, in case the page is stuck.
func (v *viewer) askClose() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.live == nil || (!v.asked.IsZero() && time.Since(v.asked) > 3*time.Second) {
		return false
	}
	if v.asked.IsZero() {
		v.asked = time.Now()
		go v.tell(session.Ctl{T: "leave"})
	}
	return true
}

func (v *viewer) session() *session.Both {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.live
}

func (v *viewer) modeFile() string { return filepath.Join(v.Dir, "view.mode") }

type pageState struct {
	T     string `json:"t"`
	S     string `json:"s"`
	Msg   string `json:"msg,omitempty"`
	AskPw bool   `json:"askpw,omitempty"`
	Peer  string `json:"peer,omitempty"`
}

func (v *viewer) tell(x any) {
	v.mu.Lock()
	page := v.page
	v.mu.Unlock()
	if page == nil {
		return // the page has not called yet
	}
	b, _ := json.Marshal(x)
	page.Write(v.ctx, websocket.MessageText, b)
}

func (v *viewer) serve(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v.mu.Lock()
	v.page, v.ctx = ws, ctx
	v.mu.Unlock()
	go v.drive()
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var c session.Ctl
		if json.Unmarshal(b, &c) != nil {
			continue
		}
		switch c.T {
		case "retry":
			select {
			case v.retry <- c.S:
			default:
			}
		case "close":
			v.close()
		case "window":
			v.window(c.S)
			if c.I == 1 { // chosen in the dialog: offer it first next time
				os.WriteFile(v.modeFile(), []byte(c.S), 0o600)
			}
		case "stay":
			v.mu.Lock()
			v.asked = time.Time{}
			v.mu.Unlock()
		case "focus": // what is copied for other programs stays here
			if s := v.session(); s != nil {
				s.ShareClipboard(c.I == 1)
			}
		case "folder":
			v.mu.Lock()
			path := v.files[int64(c.N)]
			v.mu.Unlock()
			if err := reveal(path); err != nil {
				v.tell(session.Ctl{T: "note", S: err.Error()})
			}
		case session.CChat:
			err := session.ErrNoSession
			if s := v.session(); s != nil {
				err = s.Chat(c.S)
			}
			if err != nil {
				v.tell(session.Ctl{T: "note", S: err.Error()})
			}
		case "cancel":
			if s := v.session(); s != nil {
				s.CancelFile(int64(c.N))
			}
		case session.CInput, session.CAck, session.CMonitor, session.CRelease, session.CAudio, session.CRestart, session.CSAS:
			if s := v.session(); s != nil {
				s.Send(c)
			}
		}
	}
}

func (v *viewer) connect() (*session.Both, error) {
	dial := func(ctx context.Context) (*relay.Client, error) {
		c, err := relay.Dial(ctx, v.Server, v.Key, proto.RoleViewer)
		if err != nil {
			return nil, errNoReach
		}
		return c, nil
	}
	up := make(chan struct{})
	s, err := session.ConnectBoth(v.ctx, dial, v.Target, v.Password, session.ViewerOptions{
		Clip:    clip.System(),
		OnFrame: func(b []byte) { <-up; v.page.Write(v.ctx, websocket.MessageBinary, b) },
		OnCtl: func(c session.Ctl) {
			<-up
			if c.T == session.CRestart && c.S == "" {
				v.mu.Lock()
				v.reboot = true
				v.mu.Unlock()
			}
			v.tell(c)
		},
		OnItem: func(it session.Item) {
			if it.Path != "" {
				v.mu.Lock()
				v.files[it.ID] = it.Path
				v.mu.Unlock()
			}
			v.tell(map[string]any{"t": "item", "item": it})
		},
		Save: func(ctx context.Context, it session.Item) session.Answer {
			return askSave(ctx, v.Dir, proto.FormatID(v.Target), it)
		},
		OnAudio: func(b []byte) { // told from a picture by a number no picture has
			v.page.Write(v.ctx, websocket.MessageBinary, append([]byte{255, 255, 255, 255}, b...))
		},
	})
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.live, v.reboot = s, false
	v.mu.Unlock()
	v.tell(pageState{T: "state", S: "live"})
	close(up)
	return s, nil
}

// drive runs the session through its life: connect, drop, reconnect, fail.
func (v *viewer) drive() {
	if b, err := os.ReadFile(v.modeFile()); err == nil {
		v.tell(session.Ctl{T: "window", S: string(b)})
	}
	v.tell(pageState{T: "state", S: "connecting", Msg: fmt.Sprintf("Đang kết nối tới máy %s…", proto.FormatID(v.Target)), Peer: proto.FormatID(v.Target)})
	var deadline time.Time // set while reconnecting
	rebooting := false
	for {
		s, err := v.connect()
		if err == nil {
			json.NewEncoder(os.Stdout).Encode(v.Password)
			deadline = time.Time{}
			<-s.Done()
			v.mu.Lock()
			v.live = nil
			rebooting = v.reboot
			v.mu.Unlock()
			if err = s.Err(); err != nil {
				deadline = time.Now().Add(map[bool]time.Duration{false: reconnectFor, true: rebootFor}[rebooting])
			}
		}
		if v.ctx.Err() != nil {
			return
		}
		wrong := errors.Is(err, session.ErrWrongPassword)
		var locked session.LockedError
		if !wrong && !errors.As(err, &locked) && time.Now().Before(deadline) {
			st, pause := pageState{T: "state", S: "retry", Msg: "Mất kết nối, đang nối lại…"}, time.Second
			if rebooting {
				st.Msg = "Máy kia đang khởi động lại. VView tự nối lại sau khi có người đăng nhập Windows trên máy đó."
				pause = rebootPause
			}
			v.tell(st)
			time.Sleep(pause)
			continue
		}
		deadline = time.Time{}
		st := pageState{T: "state", S: "error", AskPw: wrong}
		if err == nil {
			st.S, st.Msg = "ended", "Phiên đã kết thúc"
		} else {
			st.Msg = err.Error()
		}
		v.tell(st)
		select {
		case <-v.ctx.Done():
			return
		case pw := <-v.retry:
			if pw != "" {
				v.Password = pw
			}
			v.tell(pageState{T: "state", S: "connecting", Msg: "Đang kết nối lại…"})
		}
	}
}
