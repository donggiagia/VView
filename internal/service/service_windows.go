package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"vview/internal/about"
	"vview/internal/secret"
)

type service struct {
	store *secret.Store // the service's own ID, and what the owner's VView said
	exe   string
	sid   *windows.SID // the owner

	mu       sync.Mutex
	core     *outbox // nil while the owner's VView is not running
	said     FromCore
	known    bool
	agent    *process
	session  uint32
	user     user
	since    time.Time
	rep      report
	last     order
	told     ToCore
	nextTry  time.Time
	failures int
}

const noSession = 0xFFFFFFFF

// Run is the service process.
func Run(dir string) error {
	is, err := svc.IsWindowsService()
	if err != nil || !is {
		return errors.New("not started by Windows")
	}
	return svc.Run(Name, handler{dir})
}

type handler struct{ dir string }

func (h handler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	s, l, err := open(h.dir)
	if err != nil {
		log.Print(err)
		return true, 1
	}
	go s.accept(l)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		s.look()
		select {
		case <-tick.C:
		case r := <-req:
			switch r.Cmd {
			case svc.Interrogate:
				st <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				st <- svc.Status{State: svc.StopPending}
				l.Close()
				s.mu.Lock()
				a := s.agent
				s.agent = nil
				s.mu.Unlock()
				if a != nil {
					a.end()
				}
				return false, 0
			}
		}
	}
}

func open(dir string) (*service, net.Listener, error) {
	sid, err := Owner()
	if err != nil {
		return nil, nil, err
	}
	s := &service{sid: sid, session: noSession}
	if s.exe, err = os.Executable(); err != nil {
		return nil, nil, err
	}
	if s.store, err = secret.Open(dir); err != nil {
		return nil, nil, err
	}
	s.recall()
	l, err := winio.ListenPipe(pipeName, &winio.PipeConfig{SecurityDescriptor: pipeRights("SY", sid.String())})
	return s, l, err
}

func (s *service) recall() {
	if b := s.store.Extra(); len(b) > 0 && json.Unmarshal(b, &s.said) == nil {
		s.known, s.said.Active = true, ""
	}
}

// look sees who is at the screen, and keeps an agent there.
func (s *service) look() {
	id := windows.WTSGetActiveConsoleSessionId()
	who := nobody
	if id != noSession {
		who = s.whoIs(id)
	}
	s.mu.Lock()
	if who != s.user || id != s.session {
		s.user, s.since = who, time.Now()
	}
	var old *process
	if id != s.session {
		old, s.agent, s.session, s.nextTry, s.failures = s.agent, nil, id, time.Time{}, 0
		s.rep = report{}
	}
	if s.agent == nil && id != noSession && time.Now().After(s.nextTry) {
		a, err := startAgent(s.exe, id)
		s.failures++
		s.nextTry = time.Now().Add(min(time.Duration(s.failures)*2*time.Second, time.Minute))
		if err != nil {
			log.Printf("agent: %v", err)
		} else {
			s.agent, s.last = a, order{}
			go s.listen(a)
		}
	}
	s.direct()
	s.mu.Unlock()
	if old != nil {
		old.end()
	}
}

func (s *service) whoIs(session uint32) user {
	var t windows.Token
	switch err := windows.WTSQueryUserToken(session, &t); {
	case err == windows.ERROR_NO_TOKEN:
		return nobody
	case err != nil:
		return other // not known, so not shown
	}
	defer t.Close()
	if u, err := t.GetTokenUser(); err == nil && u.User.Sid.Equals(s.sid) {
		return owner
	}
	return other
}

// direct tells the agent and the owner's VView what now holds. s.mu is held.
func (s *service) direct() {
	m := decide(situation{known: s.known, quit: s.said.Quit, attached: s.core != nil, active: s.said.Active != "",
		user: s.user, since: time.Since(s.since), inUse: s.rep.Mode == Main && s.rep.Active != ""})
	o := order{Mode: m, Lang: s.said.Lang}
	if m != Off {
		o.Server, o.Password, o.Key = s.said.Server, s.said.Password, s.said.Key
	}
	if m == Side {
		o.Key, o.Only = s.store.Key(), s.said.Active
	}
	if s.agent != nil && !same(o, s.last) {
		s.last = o
		s.agent.tell(o)
	}
	now := ToCore{Version: about.Version}
	if m == Side && s.rep.Mode == Side {
		now.ID = s.rep.ID
	}
	if s.core != nil && now != s.told {
		s.told = now
		s.core.tell(now)
	}
}

func same(a, b order) bool {
	return a.Mode == b.Mode && string(a.Key) == string(b.Key) && a.Server == b.Server && a.Password == b.Password &&
		a.Lang == b.Lang && a.Only == b.Only
}

func (s *service) listen(a *process) {
	began := time.Now()
	for r := range a.reports {
		if r.SAS {
			code := 0
			if err := pressSAS(); err != nil {
				log.Printf("Ctrl+Alt+Del: %v", err)
				code = 1
			}
			a.tell(order{SAS: &code})
			continue
		}
		s.mu.Lock()
		if s.agent == a {
			s.rep = r
			s.direct()
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	gone := s.agent == a
	if gone {
		s.agent, s.rep = nil, report{}
		if time.Since(began) > time.Minute {
			s.failures, s.nextTry = 0, time.Time{}
		}
	}
	s.mu.Unlock()
	if gone {
		log.Print("agent stopped unexpectedly")
		a.end()
	}
}

func (s *service) accept(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go s.serve(c)
	}
}

// serve hears the owner's VView. The newest connection counts.
func (s *service) serve(c net.Conn) {
	out := newOutbox(c)
	defer out.close()
	in := bufio.NewReaderSize(c, maxLine)
	for {
		line, err := in.ReadSlice('\n')
		var m FromCore
		if err == nil {
			err = json.Unmarshal(line, &m)
		}
		s.mu.Lock()
		if err != nil || m.Quit {
			if s.core == out {
				s.core, s.said.Active = nil, ""
			}
		} else if s.core != out {
			if s.core != nil {
				s.core.close()
			}
			s.core, s.told = out, ToCore{}
		}
		if err == nil && s.keep(m) != nil {
			log.Print("could not save")
		}
		s.direct()
		s.mu.Unlock()
		if err != nil || m.Quit {
			return
		}
	}
}

// keep remembers what was said across restarts of the machine. s.mu is held.
func (s *service) keep(m FromCore) error {
	if len(m.Key) != 64 || m.Password == "" || m.Server == "" {
		return nil // not complete yet
	}
	was := s.said
	s.said, s.known = m, true
	m.Active, was.Active = "", ""
	a, _ := json.Marshal(m)
	b, _ := json.Marshal(was)
	if string(a) == string(b) {
		return nil
	}
	return s.store.SetExtra(a)
}
