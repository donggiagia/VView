package core

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	// Wake calls the other machine when it sleeps, if that is possible.
	Wake string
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
	reconnectFor = 3 * time.Minute
	// firstFor is how long the first connection may be tried again when the
	// network, not the other machine, is what failed.
	firstFor = 20 * time.Second
	// weakPause is how long a line may be silent, beyond the seconds it takes
	// to notice, before another one is made alongside.
	weakPause = time.Second
	// rebootFor is the same when the other machine is restarting, and
	// rebootPause spaces the tries so that the server does not object.
	rebootFor   = 15 * time.Minute
	rebootPause = 5 * time.Second
	// wakeFor is how long a machine that was called may take to answer, and
	// wakeTry bounds each try: the server may still take it for awake.
	wakeFor = 3 * time.Minute
	wakeTry = 15 * time.Second
)

type viewer struct {
	viewerInit
	start sync.Once
	ctx   context.Context // ends with the window
	retry chan string
	ring  chan struct{} // the other machine shall be woken; rung says so too
	rung  atomic.Bool
	back  chan struct{} // the page has returned
	close func()
	// window changes how the window fills the screen.
	window func(mode string)

	mu     sync.Mutex
	page   *page // nil while there is none
	state  pageState
	missed []any // what the page has yet to hear
	live   *line
	cut    context.CancelFunc // ends the try to connect that is under way
	out    sync.Mutex         // held while writing a picture, or changing live
	reboot bool               // the other machine is restarting
	asked  time.Time          // when the page was told to ask about closing
	files  map[int64]string   // received, by item
}

// RunViewer is the process of one remote-control window.
func RunViewer() error {
	in := bufio.NewReader(os.Stdin)
	v := &viewer{retry: make(chan string, 1), ring: make(chan struct{}, 1), back: make(chan struct{}, 1), files: map[int64]string{}}
	var end context.CancelFunc
	v.ctx, end = context.WithCancel(context.Background())
	defer end()
	if err := readInit(in, &v.viewerInit); err != nil {
		return err
	}
	i18n.Set(v.Lang)
	l, err := ui.NewLocal()
	if err != nil {
		return err
	}
	l.Handle("/ws/view", v.serve)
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
// Without a page there is nobody to ask.
func (v *viewer) askClose() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.live == nil || v.page == nil || (!v.asked.IsZero() && time.Since(v.asked) > 3*time.Second) {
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
	if v.live == nil {
		return nil
	}
	return v.live.Both
}

// line is one connection. Two may exist for a moment, when a line has gone
// silent and another is being made; only the live one reaches the page.
type line struct {
	*session.Both
	weak atomic.Bool
	turn chan struct{} // weak has changed
}

func (v *viewer) isLive(l *line) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.live == l
}

func (v *viewer) modeFile() string { return filepath.Join(v.Dir, "view.mode") }

type pageState struct {
	T     string `json:"t"`
	S     string `json:"s"`
	Msg   string `json:"msg,omitempty"`
	AskPw bool   `json:"askpw,omitempty"`
	Peer  string `json:"peer,omitempty"`
	Wake  bool   `json:"wake,omitempty"` // it can be woken, in case it sleeps
}

// page is a connection from the page. When this machine goes to sleep all
// connections of a page are cut, this one too, and it makes another later.
type page struct {
	ws  *websocket.Conn
	ctx context.Context
}

// write reports whether there was a page to write to.
func (v *viewer) write(kind websocket.MessageType, b []byte) bool {
	v.mu.Lock()
	p := v.page
	v.mu.Unlock()
	return p != nil && p.ws.Write(p.ctx, kind, b) == nil
}

func (v *viewer) tell(x any) {
	if st, ok := x.(pageState); ok {
		v.mu.Lock()
		v.state = st
		v.mu.Unlock()
	}
	b, _ := json.Marshal(x)
	v.write(websocket.MessageText, b)
}

// attach makes p the page. A session that was live starts anew: what the old
// page had yet to answer for is lost, and mostly the line is dead as well.
func (v *viewer) attach(p *page) {
	v.mu.Lock()
	old, live, missed := v.page, v.live, v.missed
	v.page, v.missed, v.asked = p, nil, time.Time{}
	first := v.state.T == ""
	if live != nil {
		v.state = pageState{T: "state", S: "retry", Msg: "Mất kết nối, đang nối lại…"}
	}
	if !first { // before anyone else writes to it
		st := v.state
		st.Peer = proto.FormatID(v.Target)
		for _, x := range append([]any{st}, missed...) {
			b, _ := json.Marshal(x)
			p.ws.Write(p.ctx, websocket.MessageText, b)
		}
	}
	v.mu.Unlock()
	if first {
		return
	}
	log.Printf("the page is back")
	if old != nil {
		old.ws.CloseNow()
	}
	select {
	case v.back <- struct{}{}:
	default:
	}
	if live != nil {
		live.Abandon()
	}
}

func (v *viewer) detach(p *page) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.page == p {
		v.page = nil
		log.Printf("the page is gone")
	}
}

func (v *viewer) serve(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 16)
	ctx, cancel := context.WithCancel(v.ctx)
	defer cancel()
	p := &page{ws, ctx}
	v.attach(p)
	defer v.detach(p)
	v.start.Do(func() { go v.drive() })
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
		case "wake":
			v.wakeUp()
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

// connect makes a connection and has the page show it, in place of any other.
func (v *viewer) connect(ctx context.Context) (*line, error) {
	dial := func(ctx context.Context) (*relay.Client, error) {
		c, err := relay.Dial(ctx, v.Server, v.Key, proto.RoleViewer)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("server: %v", err)
			}
			return nil, errNoReach
		}
		return c, nil
	}
	l, up := &line{turn: make(chan struct{}, 1)}, make(chan struct{})
	s, err := session.ConnectBoth(ctx, dial, v.Target, v.Password, session.ViewerOptions{
		Clip: clip.System(),
		OnFrame: func(b []byte) {
			<-up
			v.out.Lock() // each picture builds on the last of the same connection
			defer v.out.Unlock()
			if v.isLive(l) {
				v.write(websocket.MessageBinary, b)
			}
		},
		OnWeak: func(on bool) {
			l.weak.Store(on)
			select {
			case l.turn <- struct{}{}:
			default:
			}
		},
		OnCtl: func(c session.Ctl) {
			<-up
			if !v.isLive(l) {
				return
			}
			if c.T == session.CRestart && c.S == "" {
				v.mu.Lock()
				v.reboot = true
				v.mu.Unlock()
			}
			v.tell(c)
		},
		OnWake: func(key string) {
			v.mu.Lock()
			v.Wake = key
			v.mu.Unlock()
			json.NewEncoder(os.Stdout).Encode(wakeReport{key})
		},
		OnItem: func(it session.Item) {
			if it.Path != "" {
				v.mu.Lock()
				v.files[it.ID] = it.Path
				v.mu.Unlock()
			}
			x := map[string]any{"t": "item", "item": it}
			if b, _ := json.Marshal(x); !v.write(websocket.MessageText, b) {
				v.mu.Lock()
				v.missed = append(v.missed, x)
				v.mu.Unlock()
			}
		},
		Save: func(ctx context.Context, it session.Item) session.Answer {
			return askSave(ctx, v.Dir, proto.FormatID(v.Target), it)
		},
		OnAudio: func(b []byte) { // told from a picture by a number no picture has
			<-up
			if v.isLive(l) {
				v.write(websocket.MessageBinary, append([]byte{255, 255, 255, 255}, b...))
			}
		},
	})
	if err != nil {
		return nil, err
	}
	l.Both = s
	v.out.Lock()
	v.mu.Lock()
	v.live, v.reboot = l, false
	v.mu.Unlock()
	v.out.Unlock()
	v.tell(pageState{T: "state", S: "live"})
	close(up)
	log.Printf("viewing %s, %s", v.Target, s.Path())
	return l, nil
}

// watch returns once a connection has ended for good. When the line goes
// silent it makes another alongside, and goes on with whichever is first to
// work: the picture stays, and mostly nobody notices.
func (v *viewer) watch(l *line) *line {
	for {
		select {
		case <-l.Done():
			return l
		case <-l.turn:
		}
		if !l.weak.Load() {
			continue
		}
		v.tell(session.Ctl{T: "weak", I: 1})
		began := time.Now()
		if n := v.replace(l); n != nil {
			log.Printf("silent for %v, went on over a new connection", time.Since(began).Round(time.Second))
			l.Abandon()
			l = n
		} else if l.Err() == nil {
			log.Printf("silent for %v", time.Since(began).Round(time.Second))
		}
		v.tell(session.Ctl{T: "weak"})
	}
}

// replace tries to connect anew until that works, or until l does again or has
// ended.
func (v *viewer) replace(l *line) *line {
	ctx, cancel := context.WithCancel(v.ctx)
	defer cancel()
	made := make(chan *line, 1)
	go func() {
		pause := weakPause
		for {
			select {
			case <-ctx.Done():
				made <- nil
				return
			case <-time.After(pause):
			}
			n, err := v.connect(ctx)
			var locked session.LockedError
			if err == nil {
				made <- n
				return
			} else if errors.Is(err, session.ErrWrongPassword) || errors.As(err, &locked) {
				<-ctx.Done()
				made <- nil
				return
			}
			pause = min(pause*2, maxPause)
		}
	}()
	for {
		select {
		case n := <-made:
			return n
		case <-l.Done():
		case <-l.turn:
			if l.weak.Load() {
				continue
			}
		}
		cancel()
		return <-made // it may just have come about
	}
}

const maxPause = 5 * time.Second // the server allows 20 tries a minute

// passing says whether an error may go away by itself.
func passing(err error) bool {
	return errors.Is(err, errNoReach) || errors.Is(err, session.ErrNoPath) || errors.Is(err, session.ErrLost)
}

// drive runs the session through its life: connect, drop, reconnect, fail.
func (v *viewer) drive() {
	if b, err := os.ReadFile(v.modeFile()); err == nil {
		v.tell(session.Ctl{T: "window", S: string(b)})
	}
	v.tell(pageState{T: "state", S: "connecting", Msg: fmt.Sprintf("Đang kết nối tới máy %s…", proto.FormatID(v.Target)), Peer: proto.FormatID(v.Target), Wake: v.wakeKey() != ""})
	first := time.Now().Add(firstFor)
	var deadline time.Time // set while reconnecting
	rebooting, waking := false, false
	pause := time.Second
	for {
		var s *line
		var err error
		if v.rung.Swap(false) {
			first, deadline, rebooting, waking = time.Time{}, time.Time{}, false, false
			v.tell(pageState{T: "state", S: "waking", Msg: "Đang gọi điện thoại đánh thức máy…"})
			if err = callPhone(v.ctx, v.Server, v.Key, v.wakeKey()); err == nil {
				log.Print("the phone has called the other machine")
				waking, deadline, pause = true, time.Now().Add(wakeFor), rebootPause
				v.tell(pageState{T: "state", S: "waking", Msg: wakingText})
			}
		}
		if err == nil {
			s, err = v.try(waking)
			if err != nil && v.rung.Load() {
				continue
			}
		}
		if err == nil {
			waking = false
			v.rung.Store(false) // pressed when it was no longer needed
			json.NewEncoder(os.Stdout).Encode(v.Password)
			deadline, first, pause = time.Time{}, time.Time{}, time.Second
			for len(v.retry) > 0 { // pressed for the connection that now is there
				<-v.retry
			}
			s = v.watch(s)
			v.mu.Lock()
			v.live = nil
			rebooting = v.reboot
			v.mu.Unlock()
			if err = s.Err(); err != nil {
				log.Printf("connection lost: %v", err)
				deadline = time.Now().Add(map[bool]time.Duration{false: reconnectFor, true: rebootFor}[rebooting])
			}
		} else {
			log.Printf("connecting: %v", err)
		}
		if v.ctx.Err() != nil {
			return
		}
		select {
		case <-v.back: // the time asleep does not count
			if d := time.Now().Add(reconnectFor); !deadline.IsZero() && deadline.Before(d) {
				deadline = d
			}
		default:
		}
		if passing(err) && time.Now().Before(first) {
			time.Sleep(pause)
			continue
		}
		wrong := errors.Is(err, session.ErrWrongPassword)
		var locked session.LockedError
		if !wrong && !errors.As(err, &locked) && time.Now().Before(deadline) {
			st := pageState{T: "state", S: "retry", Msg: "Mất kết nối, đang nối lại…"}
			st.Wake = !rebooting && v.wakeKey() != ""
			if waking {
				st = pageState{T: "state", S: "waking", Msg: wakingText}
				pause = rebootPause
			} else if rebooting {
				st.Msg = "Máy kia đang khởi động lại. VView tự nối lại sau khi có người đăng nhập vào máy đó."
				pause = rebootPause
			}
			v.tell(st)
			select {
			case <-time.After(pause):
			case <-v.retry: // cannot wait
				v.tell(pageState{T: "state", S: "connecting", Msg: "Đang kết nối lại…", Wake: st.Wake})
			case <-v.ring:
			}
			pause = min(pause*3/2, maxPause)
			continue
		}
		dropped := !deadline.IsZero() && passing(err)
		deadline = time.Time{}
		st := pageState{T: "state", S: "error", AskPw: wrong}
		if err == nil {
			st.S, st.Msg = "ended", "Phiên đã kết thúc"
		} else {
			st.Msg = err.Error()
			st.Wake = mayBeAsleep(err) && v.wakeKey() != ""
			if waking && mayBeAsleep(err) {
				st.Msg = "Điện thoại đã gọi nhưng máy kia chưa trả lời. Máy có thể đã tắt hẳn hoặc chưa bật Wake-on-LAN"
			}
		}
		waking = false
		v.tell(st)
		for waiting := true; waiting; {
			select {
			case <-v.ctx.Done():
				return
			case <-v.back: // awake again, when the time was up already
				if dropped {
					deadline, waiting = time.Now().Add(reconnectFor), false
				}
			case pw := <-v.retry:
				if pw != "" {
					v.Password = pw
				}
				first, waiting = time.Now().Add(firstFor), false
			case <-v.ring:
				waiting = !v.rung.Load()
			}
		}
		pause = time.Second
		if !v.rung.Load() {
			v.tell(pageState{T: "state", S: "connecting", Msg: "Đang kết nối lại…", Wake: v.wakeKey() != ""})
		}
	}
}
