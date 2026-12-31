package core

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"log"
	"os"
	"time"

	"rsc.io/qr"

	"vview/internal/power"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/service"
	"vview/internal/session"
	"vview/internal/wake"
)

const wakingText = "Điện thoại đã gọi máy dậy. Đang chờ máy kia trả lời…"

var (
	errNoPhone    = errors.New("Không thấy điện thoại đánh thức. Kiểm tra điện thoại ở chỗ máy kia còn bật và có mạng không")
	errPhoneMute  = errors.New("Điện thoại đánh thức không trả lời. Bấm Đánh thức để thử lại")
	errPhoneClock = errors.New("Điện thoại đánh thức từ chối. Kiểm tra ngày giờ của điện thoại và của máy này")
	errPhoneNet   = errors.New("Điện thoại đánh thức không gửi được lệnh vào mạng. Kiểm tra Wi-Fi của điện thoại")
	errOldServer  = errors.New("Máy chủ này chưa có chức năng đánh thức")
)

// phoneWait is how long the server, and then the phone, may take to answer.
var phoneWait = 10 * time.Second

// callPhone has a phone near the other machine wake it, and returns once a
// phone says that it did.
func callPhone(ctx context.Context, server string, key ed25519.PrivateKey, wakeKey string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*phoneWait)
	defer cancel()
	c, err := relay.Dial(ctx, server, key, proto.RoleViewer)
	if err != nil {
		return errNoReach
	}
	defer c.Close()
	if err := c.Send(proto.Msg{Type: proto.TWake, Topic: wake.Topic(wakeKey), Data: wake.Call(wakeKey, time.Now())}); err != nil {
		return errNoReach
	}
	late := errOldServer
	limit := time.After(phoneWait)
	for {
		select {
		case <-ctx.Done():
			return late
		case <-limit:
			return late
		case m, ok := <-c.Recv():
			switch {
			case !ok:
				return errNoReach
			case m.Type == proto.TRinging:
				late, limit = errPhoneMute, time.After(phoneWait)
			case m.Type == proto.TWoke && m.Err == "":
				return nil
			case m.Type == proto.TWoke: // another phone may do better
				late, limit = errPhoneNet, time.After(2*time.Second)
				if m.Err == "clock" {
					late = errPhoneClock
				}
			case m.Type == proto.TError:
				switch m.Err {
				case proto.ErrNoPhone:
					return errNoPhone
				case proto.ErrRate:
					return session.ErrRate
				case proto.ErrSignIn:
					return session.ErrSignIn
				}
				return errOldServer
			}
		}
	}
}

// mayBeAsleep says whether an error is what a sleeping machine, or a failed
// try to wake it, looks like.
func mayBeAsleep(err error) bool {
	for _, e := range []error{session.ErrOffline, errNoPhone, errPhoneMute, errPhoneClock, errPhoneNet, errOldServer} {
		if errors.Is(err, e) {
			return true
		}
	}
	return passing(err)
}

func (v *viewer) wakeKey() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.Wake
}

// wakeUp has drive wake the other machine, whatever it is doing now.
func (v *viewer) wakeUp() {
	if v.wakeKey() == "" || v.session() != nil {
		return
	}
	v.rung.Store(true)
	v.mu.Lock()
	cut := v.cut
	v.mu.Unlock()
	if cut != nil {
		cut()
	}
	select {
	case v.ring <- struct{}{}:
	default:
	}
}

// try is connect, ended early by wakeUp.
func (v *viewer) try(waking bool) (*line, error) {
	ctx, cancel := context.WithCancel(v.ctx)
	if waking {
		ctx, cancel = context.WithTimeout(v.ctx, wakeTry)
	}
	defer cancel()
	v.mu.Lock()
	v.cut = cancel
	v.mu.Unlock()
	if v.rung.Load() {
		cancel()
	}
	return v.connect(ctx)
}

type wakeState struct {
	On bool   `json:"on"`
	QR string `json:"qr,omitempty"` // for the phone, as a picture in a data URL
	// Note is what may keep it from working.
	Note string `json:"note,omitempty"`
}

// wakeAPI tells about waking this machine, after changing it if asked to.
func (c *core) wakeAPI(in struct{ On *bool }) (any, error) {
	key := c.store.Wake()
	if in.On != nil && *in.On != (key != "") {
		if key = ""; *in.On {
			if err := arm(); err != nil {
				return nil, err
			}
			key = wake.NewKey()
		}
		if err := c.store.SetWake(key); err != nil {
			return nil, err
		}
		log.Printf("waking this machine from afar: %v", *in.On)
		c.host.TellWake()
	}
	if key == "" {
		return wakeState{}, nil
	}
	st := wakeState{On: true}
	nic, err := wake.Adapter()
	if err != nil {
		return nil, err
	}
	if err := wake.Ready(nic); err != nil {
		st.Note = err.Error()
	}
	server, err := relay.ServerURL(c.store.Settings().Server)
	if err != nil {
		return nil, err
	}
	name, _ := os.Hostname()
	code, err := qr.Encode(wake.Link(server, key, nic.HardwareAddr, name), qr.M)
	if err != nil {
		return nil, err
	}
	st.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
	return st, nil
}

func arm() error {
	nic, err := wake.Adapter()
	if err != nil {
		return err
	}
	if wake.NeedsAdmin {
		err = service.Elevated("--role=wol")
	} else {
		err = wake.Arm(nic)
	}
	if err != nil && err != service.ErrCancelled {
		log.Printf("wake-on-lan: %v", err)
		return wake.ErrArm
	}
	return err
}

const (
	awakeTick = 15 * time.Second
	// afterWaking is how long a machine that woke waits for someone, or for a
	// job, before it may sleep again.
	afterWaking = 10 * time.Minute
	// afterUse is the same once someone has been in control.
	afterUse = 30 * time.Minute
)

// vigil decides how long a machine that can be woken stays awake.
type vigil struct{ last, until time.Time }

// tick is told what is so every awakeTick. The gap between two ticks shows
// that the machine has slept in between.
func (g *vigil) tick(now time.Time, inUse, working bool) (stay, woke bool) {
	now = now.Round(0) // the other clock stands still while asleep
	woke = !g.last.IsZero() && now.Sub(g.last) > 3*awakeTick
	g.last = now
	reach := func(d time.Duration) {
		if t := now.Add(d); t.After(g.until) {
			g.until = t
		}
	}
	if woke {
		reach(afterWaking)
	}
	if inUse {
		reach(afterUse)
	}
	return working || now.Before(g.until), woke
}

// stayAwake keeps this machine from going back to sleep on whoever has woken it.
func (c *core) stayAwake() {
	var g vigil
	var release func()
	for ; ; time.Sleep(awakeTick) {
		stay, woke := g.tick(time.Now(), c.host.Active() != "", power.Working())
		if woke {
			log.Print("awake again")
			c.mu.Lock()
			if c.redial != nil {
				c.redial() // the old line is dead, which would take a while to show
			}
			c.mu.Unlock()
		}
		stay = stay && c.store.Wake() != ""
		if stay && release == nil {
			release = power.StayAwake()
		} else if !stay && release != nil {
			release()
			release = nil
		}
	}
}
