package core

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/coder/websocket"

	"vview/internal/clip"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/session"
	"vview/internal/ui"
)

type windowInit struct{ URL, Dir string }

type viewerInit struct {
	Server, Target, Password, Dir string
	Key                           ed25519.PrivateKey
}

func webDir(dir string) string { return filepath.Join(dir, "webview") }

// follow obeys the core: "show" and "quit". gone runs when the core dies.
func follow(in *bufio.Reader, w *ui.Window, gone func()) {
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			gone()
			return
		}
		switch line {
		case "show\n":
			w.Show()
		case "quit\n":
			w.Close()
		}
	}
}

// RunWindow is the main window's process.
func RunWindow() error {
	in := bufio.NewReader(os.Stdin)
	var i windowInit
	if err := readInit(in, &i); err != nil {
		return err
	}
	w, err := ui.NewWindow("VView", i.URL, webDir(i.Dir), 800, 430, true)
	if err != nil {
		return err
	}
	go follow(in, w, w.Close) // without the core this window shows nothing useful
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

// reconnectFor is how long a dropped session keeps trying to come back.
const reconnectFor = 30 * time.Second

type viewer struct {
	viewerInit
	page  *websocket.Conn
	ctx   context.Context
	retry chan string
	close func()

	mu   sync.Mutex
	live *session.Viewer
}

// RunViewer is the process of one remote-control window.
func RunViewer() error {
	in := bufio.NewReader(os.Stdin)
	v := &viewer{retry: make(chan string, 1)}
	if err := readInit(in, &v.viewerInit); err != nil {
		return err
	}
	l, err := ui.NewLocal()
	if err != nil {
		return err
	}
	var once sync.Once
	l.Handle("/ws/view", func(rw http.ResponseWriter, r *http.Request) {
		once.Do(func() { v.serve(rw, r) })
	})
	w, err := ui.NewWindow("VView "+proto.FormatID(v.Target), l.URL("viewer.html"), webDir(v.Dir), 1180, 760, false)
	if err != nil {
		return err
	}
	v.close = w.Close
	go follow(in, w, func() {}) // a restarting core must not end this session
	w.Run()
	v.mu.Lock()
	s := v.live
	v.mu.Unlock()
	if s != nil {
		s.Close()
	}
	return nil
}

type pageState struct {
	T     string `json:"t"`
	S     string `json:"s"`
	Msg   string `json:"msg,omitempty"`
	AskPw bool   `json:"askpw,omitempty"`
	Peer  string `json:"peer,omitempty"`
}

func (v *viewer) tell(x any) {
	b, _ := json.Marshal(x)
	v.page.Write(v.ctx, websocket.MessageText, b)
}

func (v *viewer) serve(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v.page, v.ctx = ws, ctx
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
		case session.CInput, session.CAck, session.CMonitor, session.CRelease:
			v.mu.Lock()
			s := v.live
			v.mu.Unlock()
			if s != nil {
				s.Send(c)
			}
		}
	}
}

func (v *viewer) connect() (*session.Viewer, error) {
	c, err := relay.Dial(v.ctx, v.Server, v.Key, proto.RoleViewer)
	if err != nil {
		return nil, errors.New("Không nối được tới máy chủ trung gian. Kiểm tra mạng và địa chỉ máy chủ")
	}
	up := make(chan struct{})
	s, err := session.Connect(v.ctx, c, v.Target, v.Password, session.ViewerOptions{
		Clip:    clip.System(),
		OnFrame: func(b []byte) { <-up; v.page.Write(v.ctx, websocket.MessageBinary, b) },
		OnCtl:   func(c session.Ctl) { <-up; v.tell(c) },
	})
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.live = s
	v.mu.Unlock()
	v.tell(pageState{T: "state", S: "live"})
	close(up)
	return s, nil
}

// drive runs the session through its life: connect, drop, reconnect, fail.
func (v *viewer) drive() {
	v.tell(pageState{T: "state", S: "connecting", Msg: "Đang kết nối tới máy " + proto.FormatID(v.Target) + "…", Peer: proto.FormatID(v.Target)})
	var deadline time.Time // set while reconnecting
	for {
		s, err := v.connect()
		if err == nil {
			json.NewEncoder(os.Stdout).Encode(v.Password)
			deadline = time.Time{}
			<-s.Done()
			v.mu.Lock()
			v.live = nil
			v.mu.Unlock()
			if err = s.Err(); err != nil {
				deadline = time.Now().Add(reconnectFor)
			}
		}
		if v.ctx.Err() != nil {
			return
		}
		wrong := errors.Is(err, session.ErrWrongPassword)
		var locked session.LockedError
		if !wrong && !errors.As(err, &locked) && time.Now().Before(deadline) {
			v.tell(pageState{T: "state", S: "retry", Msg: "Mất kết nối, đang nối lại…"})
			time.Sleep(time.Second)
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
