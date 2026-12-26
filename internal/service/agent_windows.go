package service

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"vview/internal/i18n"
	"vview/internal/input"
	"vview/internal/power"
	"vview/internal/proto"
	"vview/internal/relay"
	"vview/internal/screen"
	"vview/internal/session"
)

// order is what the service wants from the agent.
type order struct {
	Mode     Mode   `json:"mode"`
	Key      []byte `json:"key,omitempty"`
	Server   string `json:"server,omitempty"`
	Password string `json:"password,omitempty"`
	Lang     string `json:"lang,omitempty"`
	Only     string `json:"only,omitempty"` // the one ID let in as Side
	SAS      *int   `json:"sas,omitempty"`  // answer: 0 it was pressed
}

// report is what the agent says.
type report struct {
	Mode   Mode   `json:"mode"`
	ID     string `json:"id"`     // online as, or ""
	Active string `json:"active"` // controlled by, or ""
	SAS    bool   `json:"sas,omitempty"`
}

var errSAS = errors.New("Máy kia không cho gửi Ctrl+Alt+Del")

type agent struct {
	hosts map[Mode]*session.Host
	out   *json.Encoder
	sas   chan int

	mu  sync.Mutex
	now order
	rep report
}

// RunAgent is the process in front of the screen: capture, input and the
// connection. It runs as Windows in the session people see.
func RunAgent() error {
	a := &agent{out: json.NewEncoder(os.Stdout), sas: make(chan int, 1)}
	a.hosts = map[Mode]*session.Host{Side: a.host(Side), Main: a.host(Main)}
	in := bufio.NewReaderSize(os.Stdin, maxLine)
	stop := func() {} // returns once the connection is over
	for {
		line, err := in.ReadSlice('\n')
		if err != nil {
			stop()
			a.drop()
			if err == io.EOF {
				err = nil
			}
			return err
		}
		var o order
		if err := json.Unmarshal(line, &o); err != nil {
			return err
		}
		if o.SAS != nil {
			select {
			case a.sas <- *o.SAS:
			default:
			}
			continue
		}
		i18n.Set(o.Lang)
		a.mu.Lock()
		was := a.now
		a.now = o
		a.mu.Unlock()
		if o.Mode == was.Mode && o.Server == was.Server && string(o.Key) == string(was.Key) {
			continue
		}
		stop()
		a.drop()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		stop = func() { cancel(); <-done }
		go func() {
			defer close(done)
			if o.Mode != Off {
				a.online(ctx, o)
			}
		}()
	}
}

// drop ends sessions the way a lost line does, so that the other side looks
// for the machine again: by then the owner's VView may answer.
func (a *agent) drop() {
	for _, h := range a.hosts {
		h.Drop()
	}
}

func (a *agent) order() order { a.mu.Lock(); defer a.mu.Unlock(); return a.now }

func (a *agent) say(f func(*report)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rep.SAS = false
	a.rep.Mode = a.now.Mode
	f(&a.rep)
	a.out.Encode(a.rep)
}

func (a *agent) host(m Mode) *session.Host {
	return session.NewHost(session.HostOptions{
		Password:   func() string { return a.order().Password },
		NewScreen:  screen.NewFollowing,
		Input:      input.Following(),
		ScreenOnly: true,
		Restart:    power.Restart,
		Allow: func(id string) bool {
			o := a.order()
			return o.Mode == m && (m == Main || (o.Only != "" && id == o.Only))
		},
		SAS: func() error {
			a.say(func(r *report) { r.SAS = true })
			select {
			case code := <-a.sas:
				if code == 0 {
					return nil
				}
			case <-time.After(5 * time.Second):
			}
			return errSAS
		},
		OnChange: func(id string) { a.say(func(r *report) { r.Active = id }) },
	})
}

func (a *agent) online(ctx context.Context, o order) {
	defer a.say(func(r *report) { r.ID = "" })
	for wait := time.Second; ctx.Err() == nil; wait = min(wait*2, 30*time.Second) {
		c, err := relay.Dial(ctx, o.Server, ed25519.PrivateKey(o.Key), proto.RoleHost)
		if err != nil {
			log.Printf("server: %v", err)
		} else {
			wait = time.Second
			a.say(func(r *report) { r.ID = c.ID })
			a.hosts[o.Mode].Serve(ctx, c)
			c.Close()
			if ctx.Err() == nil {
				a.say(func(r *report) { r.ID = "" })
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}
