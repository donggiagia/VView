package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"vview/internal/audio"
	"vview/internal/clip"
	"vview/internal/input"
	"vview/internal/pake"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/secret"
)

// HostOptions wires a Host to the machine.
type HostOptions struct {
	Password  func() string
	NewScreen func() (screen.Source, error)
	Input     input.Sink
	Clip      clip.Board // may be nil
	// Audio captures this machine's sound until the context ends.
	Audio func(ctx context.Context, out func([]int16)) error
	// Restart restarts Windows, soon after returning.
	Restart func(force bool) error
	// OnItem reports chat and files. It must not call the Host.
	OnItem func(Item)
	// Save asks the user about a file the other machine offers. The context
	// ends if the offer is withdrawn. Without Save no file is taken.
	Save func(ctx context.Context, it Item) Answer
	// ScreenOnly leaves out chat, files, sound and the clipboard: the host is
	// a service, which must not do such things on a stranger's behalf.
	ScreenOnly bool
	// Allow, if set, decides which IDs may even try.
	Allow func(id string) bool
	// SAS, if set, presses Ctrl+Alt+Del.
	SAS func() error
	// Wake is the key for waking this machine, or "" if that is off. May be nil.
	Wake func() string
	// OnChange reports the ID now in control, or "" when nobody is.
	OnChange func(viewerID string)
}

// Host accepts control sessions. It outlives reconnections to the server.
type Host struct {
	opt  HostOptions
	lock *Lockout

	mu     sync.Mutex
	active *hostSession
	secure string // ID that shows what this host cannot
}

// NewHost creates a Host.
func NewHost(o HostOptions) *Host {
	return &Host{opt: o, lock: NewLockout(time.Now)}
}

type pending struct {
	src   string
	inbox chan packet
	turn  chan []proto.ICE
	gone  context.CancelFunc
}

const (
	maxPending   = 24 // callers who have not finished connecting
	maxPerSource = 8
	helloWait    = 12 * time.Second // until the password is proven
)

// Serve answers connection requests until the server connection ends.
func (h *Host) Serve(ctx context.Context, c *relay.Client) {
	pend := map[string]*pending{}
	done := make(chan string, 16)
	for {
		select {
		case <-ctx.Done():
			return
		case sid := <-done:
			delete(pend, sid)
		case m, ok := <-c.Recv():
			if !ok {
				return
			}
			p := pend[m.SID]
			switch m.Type {
			case proto.TIncoming:
				same := 0
				for _, q := range pend {
					if q.src == m.Src {
						same++
					}
				}
				if len(pend) >= maxPending || same >= maxPerSource {
					c.Send(proto.Msg{Type: proto.TClose, SID: m.SID})
					continue
				}
				pctx, cancel := context.WithTimeout(ctx, 40*time.Second)
				p = &pending{src: m.Src, inbox: make(chan packet, 8), turn: make(chan []proto.ICE, 1), gone: cancel}
				pend[m.SID] = p
				go func() {
					defer cancel()
					h.accept(pctx, c, m, p)
					select {
					case done <- m.SID:
					case <-ctx.Done():
					}
				}()
			case proto.TRelay:
				var k packet
				if p == nil || json.Unmarshal(m.Data, &k) != nil {
					continue
				}
				select {
				case p.inbox <- k:
				default:
					p.gone()
				}
			case proto.TTurn:
				if p != nil {
					select {
					case p.turn <- m.ICE:
					default:
					}
				}
			case proto.TClose:
				if p != nil {
					p.gone()
				}
			}
		}
	}
}

func (p *pending) next(ctx context.Context, kind string) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case k := <-p.inbox:
		if k.K != kind {
			return nil, errors.New("unexpected packet")
		}
		return k.D, nil
	}
}

func (h *Host) accept(ctx context.Context, c *relay.Client, in proto.Msg, p *pending) {
	send := func(k packet) error {
		b, _ := json.Marshal(k)
		return c.Send(proto.Msg{Type: proto.TRelay, SID: in.SID, Data: b})
	}
	established := false
	var at steps
	at.next("password")
	refused := false
	defer func() {
		if !established {
			if !refused && ctx.Err() == nil {
				logf("call from %s came to nothing: %v", in.From, &at)
			}
			// Give the last packet time to arrive before the session closes.
			time.Sleep(300 * time.Millisecond)
			c.Send(proto.Msg{Type: proto.TClose, SID: in.SID})
		}
	}()

	if h.opt.Allow != nil && !h.opt.Allow(in.From) {
		return
	}
	// Callers who say nothing must not take up the places of others.
	soon, cancel := context.WithTimeout(ctx, helloWait)
	defer cancel()
	msgA, err := p.next(soon, pkA)
	if err != nil {
		return
	}
	if ok, wait := h.lock.Begin(in.Src); !ok {
		logf("connection from %s refused: too many wrong passwords", in.From)
		refused = true
		send(packet{K: pkFail, Err: "locked", Wait: int(wait.Seconds()) + 1})
		return
	}
	msgB, st, err := pake.Respond(secret.Normalize(h.opt.Password()), in.From, c.ID, msgA)
	if err != nil || send(packet{K: pkB, D: msgB}) != nil {
		return
	}
	proof, err := p.next(soon, pkC)
	if err != nil {
		return
	}
	proof, keys, err := st.Verify(proof)
	if err != nil {
		logf("connection from %s refused: wrong password", in.From)
		refused = true
		send(packet{K: pkFail, Err: "password"})
		return
	}
	h.lock.Success(in.Src)
	if send(packet{K: pkD, D: proof}) != nil {
		return
	}

	// The password is proven; everything below is encrypted with it.
	h.mu.Lock()
	old := h.active
	h.mu.Unlock()
	if old != nil {
		if old.from != in.From {
			logf("connection from %s refused: busy", in.From)
			refused = true
			send(packet{K: pkFail, Err: "busy"})
			return
		}
		// The same viewer is coming back. The old connection may yet recover,
		// so it stays until the new one is there.
	}
	at.next("relays")
	ice := c.ICE
	if c.Send(proto.Msg{Type: proto.TTurn, SID: in.SID}) == nil {
		select {
		case t := <-p.turn:
			if len(t) > 0 {
				ice = t
			}
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
			return
		}
	}
	b, _ := json.Marshal(ice)
	if send(packet{K: pkE, D: keys.Seal(b)}) != nil {
		return
	}
	s := &hostSession{h: h, from: in.From, email: proto.CleanEmail(in.Email), sel: make(chan int, 4), watch: make(chan bool, 4), acks: make(chan uint32, 16)}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if s.pc, err = newPeer(ice, true); err != nil {
		return
	}
	s.setup()
	at.next("their addresses")
	sealed, err := p.next(ctx, pkE)
	if err == nil {
		b, err = keys.Open(sealed)
	}
	var offer webrtc.SessionDescription
	if err != nil || json.Unmarshal(b, &offer) != nil {
		discard(s.pc)
		return
	}
	theirs := offer.SDP
	at.next("own addresses")
	offer.SDP, _, _ = split(theirs, "")
	if err = s.pc.SetRemoteDescription(offer); err == nil {
		var ans webrtc.SessionDescription
		if ans, err = s.pc.CreateAnswer(nil); err == nil {
			if b, err = describe(s.pc, ans); err == nil {
				err = send(packet{K: pkE, D: keys.Seal(b)})
				_, first, late := split(theirs, s.pc.LocalDescription().SDP)
				tryAddresses(s.pc, first, late)
			}
		}
	}
	if err != nil {
		discard(s.pc)
		return
	}
	at.next(fmt.Sprintf("way (mine %s; theirs %s)", kinds(s.pc.LocalDescription().SDP), kinds(theirs)))
	select {
	case <-s.ready:
	case <-ctx.Done():
		discard(s.pc)
		return
	}
	h.mu.Lock()
	old = h.active
	if old != nil && old.from != in.From { // someone else got in meanwhile
		h.mu.Unlock()
		discard(s.pc)
		return
	}
	h.active = s
	h.mu.Unlock()
	established = true
	at.next("")
	if old != nil {
		old.end(false)
		logf("session with %s goes on: %v; %s", in.From, &at, way(s.pc))
	} else {
		logf("session started by %s: %v; %s", in.From, &at, way(s.pc))
		h.changed(in.From)
	}
	go s.run()
}

func (h *Host) changed(id string) {
	if h.opt.OnChange != nil {
		h.opt.OnChange(id)
	}
}

// Active is the ID in control, or "".
func (h *Host) Active() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == nil {
		return ""
	}
	return h.active.from
}

func (h *Host) sendCaps(s *hostSession) {
	h.mu.Lock()
	c := caps
	if h.opt.ScreenOnly {
		c = "screen"
		if h.opt.Restart != nil {
			c += " reboot"
		}
	}
	if h.opt.SAS != nil {
		c += " sas"
	}
	if h.secure != "" {
		c += " " + CapSecure + h.secure
	}
	h.mu.Unlock()
	s.ctl.sendCtl(Ctl{T: CCaps, S: c})
}

// TellWake lets whoever is in control know how to wake this machine from now on.
func (h *Host) TellWake() {
	h.mu.Lock()
	s := h.active
	h.mu.Unlock()
	if s != nil && h.opt.Wake != nil {
		s.ctl.sendCtl(Ctl{T: CWake, S: h.opt.Wake()})
	}
}

// SetSecure names the ID that shows this machine's sign-in, lock and UAC
// screens, or "" while there is none.
func (h *Host) SetSecure(id string) {
	h.mu.Lock()
	s, same := h.active, h.secure == id
	h.secure = id
	h.mu.Unlock()
	if s != nil && !same {
		h.sendCaps(s)
	}
}

// Who is the address of the person in control, or "" when it is not known.
func (h *Host) Who() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == nil {
		return ""
	}
	return h.active.email
}

// Disconnect ends the current session, telling the viewer it was on purpose.
func (h *Host) Disconnect() {
	h.mu.Lock()
	s := h.active
	h.mu.Unlock()
	if s != nil {
		s.end(true)
	}
}

// Drop ends the current session as if the line had failed, so that the viewer
// tries to come back.
func (h *Host) Drop() {
	h.mu.Lock()
	s := h.active
	h.mu.Unlock()
	if s != nil {
		s.end(false)
	}
}

func (h *Host) talk() (*talk, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == nil {
		return nil, ErrNoSession
	}
	return h.active.talk, nil
}

// Chat sends a message to whoever is in control.
func (h *Host) Chat(text string) error {
	t, err := h.talk()
	if err != nil {
		return err
	}
	return t.chat(text)
}

// SendFile sends a file to whoever is in control and waits until it is there.
func (h *Host) SendFile(ctx context.Context, name string, size int64, r io.Reader) error {
	t, err := h.talk()
	if err != nil {
		return err
	}
	return t.send(ctx, name, size, r)
}

// CancelFile stops a file going either way.
func (h *Host) CancelFile(id int64) {
	if t, err := h.talk(); err == nil {
		t.cancel(id)
	}
}

type hostSession struct {
	h      *Host
	from   string
	email  string // who signed in there, if the server knows
	pc     *webrtc.PeerConnection
	began  time.Time
	ctl    *pipe
	video  *pipe
	ready  chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once

	keys *input.Tracker
	clip *clip.Sync
	mon  atomic.Pointer[screen.Monitor]
	sel  chan int
	// watch turns the pictures off and on
	watch chan bool
	acks  chan uint32
	talk  *talk

	moves, png atomic.Bool // what the viewer can do with pictures

	audioMu  sync.Mutex
	audio    *webrtc.DataChannel
	audioOff context.CancelFunc // set while sound is being sent
}

func (s *hostSession) setup() {
	s.ready = make(chan struct{})
	s.keys = input.NewTracker(s.h.opt.Input)
	if s.h.opt.Clip != nil {
		s.clip = clip.NewSync(s.h.opt.Clip, func(t string) { s.ctl.sendCtl(Ctl{T: CClip, S: t}) })
	}
	s.talk = newTalk(s.ctx, func(c Ctl) error { return s.ctl.sendCtl(c) }, s.h.opt.OnItem, s.h.opt.Save)
	var mu sync.Mutex
	opened := 0
	hasFile := false
	s.pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		p := &pipe{dc: dc, max: maxCtl}
		mu.Lock()
		switch {
		case dc.Label() == "ctl" && s.ctl == nil:
			s.ctl = p
			dc.OnMessage(func(m webrtc.DataChannelMessage) {
				b, err := p.add(m.Data)
				if err != nil {
					go s.end(false)
				} else if b != nil {
					s.control(b)
				}
			})
		case dc.Label() == "video" && s.video == nil:
			s.video = p
		case s.h.opt.ScreenOnly:
			mu.Unlock()
			dc.Close()
			return
		case dc.Label() == "file" && !hasFile:
			hasFile = true
			mu.Unlock()
			s.talk.use(dc)
			return
		case dc.Label() == "audio":
			mu.Unlock()
			s.audioMu.Lock()
			s.audio = dc
			s.audioMu.Unlock()
			return
		default:
			mu.Unlock()
			dc.Close()
			return
		}
		mu.Unlock()
		dc.OnOpen(func() {
			mu.Lock()
			defer mu.Unlock()
			if opened++; opened == 2 {
				close(s.ready)
			}
		})
	})
	since := time.Now()
	s.began = since
	s.pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		noteStates("host", st, &since)
		switch st {
		case webrtc.PeerConnectionStateDisconnected:
			s.keys.ReleaseAll() // do not leave a key held while the network is out
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			go s.end(false)
		}
	})
}

func (s *hostSession) control(b []byte) {
	var c Ctl
	if json.Unmarshal(b, &c) != nil || s.ctx.Err() != nil {
		return
	}
	switch c.T {
	case CInput:
		if m := s.mon.Load(); m != nil && c.E != nil {
			if err := s.keys.Apply(*c.E, *m); err != nil && c.E.T != input.Move {
				s.ctl.sendCtl(Ctl{T: CRefused})
			}
		}
	case CCaps:
		can := strings.Fields(c.S)
		s.moves.Store(slices.Contains(can, capMove))
		s.png.Store(slices.Contains(can, capPNG))
	case CRelease:
		s.keys.ReleaseAll()
	case CAck:
		select {
		case s.acks <- c.N:
		default:
		}
	case CMonitor:
		select {
		case s.sel <- c.I:
		default:
		}
	case CWatch:
		select {
		case s.watch <- c.I == 1:
		default:
		}
	case CSAS:
		if s.h.opt.SAS != nil {
			go func() {
				if err := s.h.opt.SAS(); err != nil {
					s.ctl.sendCtl(Ctl{T: CSAS, S: err.Error()})
				}
			}()
		}
	case CClip:
		if s.clip != nil {
			s.clip.Remote(c.S)
		}
	case CChat:
		if !s.h.opt.ScreenOnly {
			s.talk.heard(c.S)
		}
	case CAudio:
		s.sound(c.I == 1)
	case CRestart:
		go s.restart(c.I == 1)
	case CBye:
		go s.end(false)
	}
}

// sound starts or stops sending what this machine plays.
func (s *hostSession) sound(on bool) {
	s.audioMu.Lock()
	defer s.audioMu.Unlock()
	if on == (s.audioOff != nil) {
		return
	}
	if !on {
		s.audioOff()
		s.audioOff = nil
		return
	}
	dc := s.audio
	if dc == nil || s.h.opt.Audio == nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.audioOff = cancel
	go func() {
		var enc audio.Encoder
		quiet := 0
		err := s.h.opt.Audio(ctx, func(pcm []int16) {
			quiet++
			for _, v := range pcm {
				if v != 0 {
					quiet = 0
					break
				}
			}
			// Sound that is late is worthless, so none waits in a queue.
			if quiet < 10 && ctx.Err() == nil && dc.BufferedAmount() < 16*audio.PacketSize {
				dc.Send(enc.Encode(pcm))
			}
		})
		if err != nil && ctx.Err() == nil {
			logf("sound: %v", err)
			s.audioMu.Lock()
			s.audioOff = nil
			s.audioMu.Unlock()
			cancel()
			s.ctl.sendCtl(Ctl{T: CAudio, S: err.Error()})
		}
	}()
}

func (s *hostSession) restart(force bool) {
	if s.h.opt.Restart == nil {
		return
	}
	logf("restart asked by %s", s.from)
	c := Ctl{T: CRestart}
	if err := s.h.opt.Restart(force); err != nil {
		logf("restart: %v", err)
		c.S = err.Error()
	}
	s.ctl.sendCtl(c)
}

func (s *hostSession) end(tell bool) {
	s.once.Do(func() {
		s.cancel()
		s.keys.ReleaseAll()
		if tell && s.ctl != nil {
			s.ctl.sendCtl(Ctl{T: CBye})
			time.Sleep(300 * time.Millisecond)
		}
		discard(s.pc)
		s.h.mu.Lock()
		was := s.h.active == s
		if was {
			s.h.active = nil
		}
		s.h.mu.Unlock()
		if was {
			logf("session with %s ended after %v", s.from, time.Since(s.began).Round(time.Second))
			s.h.changed("")
		}
	})
}

const (
	framePause  = 33 * time.Millisecond // at most 30 pictures a second
	blockedWait = 500 * time.Millisecond
	settleAfter = 400 * time.Millisecond

	// Quality while things change; Refine sharpens the picture once still.
	qualityFirst = 50
	qualityLeast = 35
	qualityMost  = 70
)

// shot is one capture together with what was true at that moment.
type shot struct {
	img    *image.RGBA
	err    error
	mons   []screen.Monitor
	cur    int
	mon    screen.Monitor
	cursor string
	took   time.Duration
}

const keepMonitor = -1 << 30

// capture takes a picture for every request; a request may first switch
// monitor. Capturing on its own thread lets the previous picture compress
// meanwhile.
func (s *hostSession) capture(want <-chan int, shots chan<- shot) {
	runtime.LockOSThread() // GDI handles belong to a thread
	defer runtime.UnlockOSThread()
	defer close(shots)
	scr, err := s.h.opt.NewScreen()
	if err != nil {
		logf("screen capture: %v", err)
		return
	}
	defer scr.Close()
	var bufs [2]*image.RGBA // one is being compressed while the other fills
	for i := 0; ; i ^= 1 {
		var sel int
		select {
		case <-s.ctx.Done():
			return
		case sel = <-want:
		}
		if sel != keepMonitor {
			scr.Select(sel)
		}
		var sh shot
		var img *image.RGBA
		began := time.Now()
		img, sh.err = scr.Grab()
		sh.took = time.Since(began)
		if sh.err == nil {
			if bufs[i] == nil || bufs[i].Rect.Size() != img.Rect.Size() {
				bufs[i] = image.NewRGBA(image.Rect(0, 0, img.Rect.Dx(), img.Rect.Dy()))
			}
			copy(bufs[i].Pix, img.Pix)
			sh.img = bufs[i]
		}
		sh.mons = scr.Monitors()
		sh.cur, sh.mon = scr.Current()
		sh.cursor = scr.Cursor()
		select {
		case <-s.ctx.Done():
			return
		case shots <- sh:
		}
	}
}

func (s *hostSession) run() {
	defer s.end(false)
	s.h.sendCaps(s)
	if s.h.opt.Wake != nil {
		s.ctl.sendCtl(Ctl{T: CWake, S: s.h.opt.Wake()})
	}
	if s.clip != nil {
		go s.clip.Run(s.ctx)
	}
	want, shots := make(chan int, 1), make(chan shot)
	go s.capture(want, shots)

	enc := screen.NewEncoder()
	quality := qualityFirst
	line := newPace(time.Now, trip(s.pc))
	var grabbed, packed time.Duration
	grabs := 0
	out := newTally(func() string {
		n := time.Duration(max(grabs, 1))
		s := fmt.Sprintf("capture %s and compression %s each of %d, quality %d, line %d KB/s, round trip %s",
			ms(grabbed/n), ms(packed/n), grabs, quality, int(line.rate()/1000), ms(line.trip()))
		grabbed, packed, grabs = 0, 0, 0
		return s
	})
	var mons []screen.Monitor
	curMon := -1
	cursor := ""
	blocked, asked := false, false
	sel := keepMonitor
	paused := false
	lastChange := time.Now()
	next := time.Now()

	ask := func() {
		asked = true
		next = time.Now().Add(framePause)
		want <- sel
		sel = keepMonitor
	}

	for {
		var timer <-chan time.Time
		if !paused && !asked && line.room() > 0 {
			timer = time.After(time.Until(next))
		}
		var sh shot
		select {
		case <-s.ctx.Done():
			return
		case n := <-s.acks:
			line.acked(n)
			continue
		case sel = <-s.sel:
			s.keys.ReleaseAll()
			continue
		case on := <-s.watch:
			s.keys.ReleaseAll()
			paused = !on
			// Start over: the viewer has been looking at something else.
			enc.Reset()
			line.forget()
			curMon, cursor, blocked = -1, "", false
			next = time.Now()
			continue
		case <-timer:
			ask()
			continue
		case got, ok := <-shots:
			if !ok {
				return
			}
			sh, asked = got, false
			grabbed += sh.took
			grabs++
			if s := out.due(); s != "" {
				logf("sent %s", s)
			}
			if paused {
				continue
			}
		}

		if sh.err != nil {
			if !blocked {
				blocked = true
				logf("the screen cannot be captured: %v", sh.err)
				s.keys.ReleaseAll()
				if s.ctl.sendCtl(Ctl{T: CBlocked, I: 1}) != nil {
					return
				}
			}
			next = time.Now().Add(blockedWait)
			continue
		}
		if blocked {
			blocked = false
			logf("the screen can be captured again")
			enc.Reset()
			s.ctl.sendCtl(Ctl{T: CBlocked})
		}
		if sh.cur != curMon || !slices.Equal(sh.mons, mons) {
			mons, curMon = sh.mons, sh.cur
			logf("showing monitor %d of %d, %dx%d", curMon+1, len(mons), sh.mon.W, sh.mon.H)
			s.mon.Store(&sh.mon)
			enc.Reset()
			if s.ctl.sendCtl(Ctl{T: CMons, Mons: mons, I: curMon}) != nil {
				return
			}
		}
		if sh.cursor != cursor {
			cursor = sh.cursor
			s.ctl.sendCtl(Ctl{T: CCursor, S: cursor})
		}
		room := line.room()
		if room == 0 {
			continue // the next picture will be newer
		}
		if time.Now().After(next) && line.under > 0 {
			ask() // running behind: capture the next picture while this one compresses
		}
		enc.Moves, enc.PNG = s.moves.Load(), s.png.Load()
		began := time.Now()
		f, ok, more, err := enc.Encode(sh.img, quality, room)
		packed += time.Since(began)
		switch {
		case err != nil:
		case ok:
			lastChange = time.Now()
			if more {
				quality = max(quality-5, qualityLeast)
			} else {
				quality = min(quality+2, qualityMost)
			}
		case line.under == 0 && time.Since(lastChange) > settleAfter:
			f, ok, err = enc.Refine(room / 2)
		}
		if err != nil {
			logf("encode: %v", err)
			return
		}
		if ok {
			b := f.Marshal()
			line.sent(f.Seq, len(b))
			out.add(len(b))
			if s.video.send(b) != nil {
				return
			}
		}
	}
}
