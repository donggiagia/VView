package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"vview/internal/clip"
	"vview/internal/pake"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/secret"
	"vview/internal/wake"
)

// ViewerOptions receives what the host sends. Callbacks run one at a time
// per channel.
type ViewerOptions struct {
	OnFrame func([]byte) // a marshalled screen.Frame; must be acknowledged
	OnCtl   func(Ctl)
	Clip    clip.Board // may be nil
	OnItem  func(Item) // chat and files; must not call the Viewer
	OnAudio func([]byte)
	OnWeak  func(bool) // nothing has arrived for a while, or it does again
	// OnWake learns the key for waking the other machine, or "" if that is off.
	OnWake func(key string)
	// Save asks the user about a file the other machine offers. The context
	// ends if the offer is withdrawn. Without Save no file is taken.
	Save func(ctx context.Context, it Item) Answer
}

// Viewer is a live session controlling another machine.
type Viewer struct {
	pc   *webrtc.PeerConnection
	ctl  *pipe
	c    *relay.Client
	done chan struct{}
	once sync.Once
	err  error // nil when ended on purpose
	clip *clip.Sync
	talk *talk
}

// noPathAfter is how long to look for a way once all addresses are known.
var noPathAfter = 15 * time.Second

// Connect asks target for control. It closes c on failure or when the
// session ends.
func Connect(ctx context.Context, c *relay.Client, target, pw string, o ViewerOptions) (_ *Viewer, err error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var at steps
	at.next("call")
	defer func() {
		if err != nil {
			c.Close()
			if ctx.Err() != nil && errors.Is(err, context.DeadlineExceeded) {
				err = ErrNoPath
			}
			if why := context.Cause(ctx); !errors.Is(why, context.Canceled) {
				logf("connect: %v; %v", &at, err)
			}
		}
	}()
	if target, err = proto.ParseID(target); err != nil {
		return nil, err
	}
	recv := func() (proto.Msg, error) {
		select {
		case <-ctx.Done():
			return proto.Msg{}, ctx.Err()
		case m, ok := <-c.Recv():
			switch {
			case !ok:
				return m, ErrLost
			case m.Type == proto.TError && m.Err == proto.ErrOffline:
				return m, ErrOffline
			case m.Type == proto.TError && m.Err == proto.ErrSignIn:
				return m, ErrSignIn
			case m.Type == proto.TError && m.Err == proto.ErrRate:
				return m, ErrRate
			case m.Type == proto.TError:
				return m, errors.New(m.Err)
			case m.Type == proto.TClose:
				return m, ErrLost
			}
			return m, nil
		}
	}
	if err = c.Send(proto.Msg{Type: proto.TConnect, Target: target}); err != nil {
		return nil, err
	}
	m, err := recv()
	if err != nil {
		return nil, err
	}
	sid := m.SID
	send := func(k packet) error {
		b, _ := json.Marshal(k)
		return c.Send(proto.Msg{Type: proto.TRelay, SID: sid, Data: b})
	}
	next := func(kind string) ([]byte, error) {
		m, err := recv()
		if err != nil {
			return nil, err
		}
		var k packet
		if err := json.Unmarshal(m.Data, &k); err != nil {
			return nil, err
		}
		if k.K == pkFail {
			switch k.Err {
			case "password":
				return nil, ErrWrongPassword
			case "locked":
				return nil, LockedError{time.Duration(k.Wait) * time.Second}
			case "busy":
				return nil, ErrBusy
			}
			return nil, ErrLost
		}
		if k.K != kind {
			return nil, errors.New("unexpected packet")
		}
		return k.D, nil
	}

	at.next("password")
	st, msgA, err := pake.Start(secret.Normalize(pw), c.ID, target)
	if err != nil {
		return nil, err
	}
	if err = send(packet{K: pkA, D: msgA}); err != nil {
		return nil, err
	}
	b, err := next(pkB)
	if err != nil {
		return nil, err
	}
	proof, keys, err := st.Finish(b)
	if err != nil {
		return nil, err
	}
	if err = send(packet{K: pkC, D: proof}); err != nil {
		return nil, err
	}
	if b, err = next(pkD); err != nil {
		return nil, err
	}
	if err = keys.CheckHost(b); err != nil {
		return nil, ErrWrongPassword
	}
	open := func(dst any) error {
		b, err := next(pkE)
		if err != nil {
			return err
		}
		if b, err = keys.Open(b); err != nil {
			return err
		}
		return json.Unmarshal(b, dst)
	}
	at.next("relays")
	var ice []proto.ICE
	if err = open(&ice); err != nil {
		return nil, err
	}

	at.next("own addresses")
	pc, err := newPeer(ice, false)
	if err != nil {
		return nil, err
	}
	v := &Viewer{c: c, done: make(chan struct{}), pc: pc}
	life, over := context.WithCancel(context.Background())
	defer func() {
		if err != nil {
			over()
			discard(pc)
		}
	}()
	ready := make(chan struct{}, 2)
	failed := make(chan struct{})
	var failOnce sync.Once
	ctl, err := v.pc.CreateDataChannel("ctl", nil)
	if err != nil {
		return nil, err
	}
	vid, err := v.pc.CreateDataChannel("video", nil)
	if err != nil {
		return nil, err
	}
	v.ctl = &pipe{dc: ctl, max: maxCtl}
	video := &pipe{dc: vid, max: maxVideo}
	if o.Clip != nil {
		v.clip = clip.NewSync(o.Clip, func(t string) { v.Send(Ctl{T: CClip, S: t}) })
	}
	for _, d := range []*webrtc.DataChannel{ctl, vid} {
		d.OnOpen(func() { ready <- struct{}{} })
	}
	v.talk = newTalk(life, func(c Ctl) error { return v.ctl.sendCtl(c) }, o.OnItem, o.Save)
	file, err := v.pc.CreateDataChannel("file", nil)
	if err != nil {
		return nil, err
	}
	v.talk.use(file)
	never, once := false, uint16(0) // late sound is not worth repeating
	sound, err := v.pc.CreateDataChannel("audio", &webrtc.DataChannelInit{Ordered: &never, MaxRetransmits: &once})
	if err != nil {
		return nil, err
	}
	sound.OnMessage(func(m webrtc.DataChannelMessage) {
		if o.OnAudio != nil {
			o.OnAudio(m.Data)
		}
	})
	ctl.OnMessage(func(m webrtc.DataChannelMessage) {
		b, err := v.ctl.add(m.Data)
		if err != nil {
			go v.finish(ErrLost)
			return
		}
		var c Ctl
		if b == nil || json.Unmarshal(b, &c) != nil {
			return
		}
		switch c.T {
		case CBye:
			go v.finish(nil)
		case CChat:
			v.talk.heard(c.S)
		case CClip:
			if v.clip != nil {
				v.clip.Remote(c.S)
			}
		case CWake:
			if o.OnWake != nil && (c.S == "" || wake.Valid(c.S)) {
				o.OnWake(c.S)
			}
		case CMons, CCursor, CBlocked, CRefused, CCaps, CAudio, CRestart, CSAS:
			// Anything else could pass for a message of our own program.
			if len(c.Mons) > 64 || len(c.S) > 1000 {
				return
			}
			o.OnCtl(c)
		}
	})
	seen := newTally(func() string { return "round trip " + ms(trip(pc)) })
	vid.OnMessage(func(m webrtc.DataChannelMessage) {
		b, err := video.add(m.Data)
		if b != nil {
			seen.add(len(b))
		}
		if s := seen.due(); s != "" {
			logf("received %s", s)
		}
		if err != nil {
			go v.finish(ErrLost)
		} else if b != nil {
			o.OnFrame(b)
		}
	})
	since := time.Now()
	v.pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		noteStates("viewer", st, &since)
		if o.OnWeak != nil && (st == webrtc.PeerConnectionStateDisconnected || st == webrtc.PeerConnectionStateConnected) {
			o.OnWeak(st == webrtc.PeerConnectionStateDisconnected)
		}
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			failOnce.Do(func() { close(failed) })
			go v.finish(ErrLost)
		}
	})
	offer, err := v.pc.CreateOffer(nil)
	if err != nil {
		return nil, err
	}
	if b, err = describe(v.pc, offer); err != nil {
		return nil, err
	}
	if err = send(packet{K: pkE, D: keys.Seal(b)}); err != nil {
		return nil, err
	}
	at.next("answer")
	var ans webrtc.SessionDescription
	if err = open(&ans); err != nil {
		return nil, err
	}
	at.next(fmt.Sprintf("way (mine %s; theirs %s)", kinds(pc.LocalDescription().SDP), kinds(ans.SDP)))
	var first, late []string
	ans.SDP, first, late = split(ans.SDP, pc.LocalDescription().SDP)
	if err = pc.SetRemoteDescription(ans); err != nil {
		return nil, err
	}
	tryAddresses(pc, first, late)
	noPath := time.After(noPathAfter)
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case <-failed:
			return nil, ErrNoPath
		case <-noPath:
			return nil, ErrNoPath
		case <-ctx.Done():
			return nil, ErrNoPath
		}
	}
	at.next("")
	logf("connect: %v; %s", &at, way(pc))
	v.Send(Ctl{T: CCaps, S: capMove + " " + capPNG})
	go func() { <-v.done; over() }()
	go func() { // keep the server connection drained for as long as it lives
		for range c.Recv() {
		}
	}()
	if v.clip != nil {
		cctx, stop := context.WithCancel(context.Background())
		go v.clip.Run(cctx)
		go func() { <-v.done; stop() }()
	}
	return v, nil
}

func (v *Viewer) finish(err error) {
	v.once.Do(func() {
		v.err = err
		close(v.done)
		discard(v.pc)
		v.c.Close()
	})
}

// Send delivers a control message to the host.
func (v *Viewer) Send(c Ctl) error { return v.ctl.sendCtl(c) }

// ShareClipboard says whether what is copied on this machine now goes to the
// other one. While off, only its last text is sent later on.
func (v *Viewer) ShareClipboard(on bool) {
	if v.clip != nil {
		v.clip.Hold(!on)
	}
}

// Chat sends a message.
func (v *Viewer) Chat(text string) error { return v.talk.chat(text) }

// SendFile sends a file and waits until it is there.
func (v *Viewer) SendFile(ctx context.Context, name string, size int64, r io.Reader) error {
	return v.talk.send(ctx, name, size, r)
}

// CancelFile stops a file going either way.
func (v *Viewer) CancelFile(id int64) { v.talk.cancel(id) }

// Done is closed when the session ends.
func (v *Viewer) Done() <-chan struct{} { return v.done }

// Path is "direct" or "relayed".
func (v *Viewer) Path() string { return path(v.pc) }

// Abandon ends this connection because another has taken its place.
func (v *Viewer) Abandon() { v.finish(ErrLost) }

// Err is nil if the session was ended on purpose by either side.
func (v *Viewer) Err() error { return v.err }

// Close ends the session on purpose.
func (v *Viewer) Close() {
	select {
	case <-v.done:
		return
	default:
	}
	v.Send(Ctl{T: CBye})
	time.Sleep(200 * time.Millisecond)
	v.finish(nil)
}
