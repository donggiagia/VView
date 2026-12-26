package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"time"

	"vview/internal/about"
	"vview/internal/i18n"
	"vview/internal/service"
)

// link is the connection to VView's Windows service, which shows the sign-in,
// lock and UAC screens. Most machines have none.
type link struct {
	service.State
	Linked bool `json:"linked"` // it answers, and works for this person
	Old    bool `json:"old"`    // it is of another version

	changed chan struct{}
	conn    net.Conn
}

// linkChanged has the service told what now holds.
func (c *core) linkChanged() {
	select {
	case c.link.changed <- struct{}{}:
	default:
	}
}

func (c *core) forService() service.FromCore {
	pw, _ := c.store.Password()
	return service.FromCore{Key: c.store.Key(), Server: c.store.Settings().Server, Password: pw, Lang: i18n.Current(), Active: c.host.Active()}
}

func (c *core) linkLoop() {
	for {
		st := service.Status()
		c.mu.Lock()
		c.link.State = st
		c.mu.Unlock()
		if st.Running {
			c.linkOnce()
		}
		time.Sleep(3 * time.Second)
	}
}

func (c *core) linkOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	conn, err := service.Dial(ctx)
	cancel()
	if err != nil {
		if errors.Is(err, service.ErrImpostor) {
			log.Print(err)
		}
		return
	}
	defer conn.Close()
	c.mu.Lock()
	c.link.conn = conn
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.link.conn, c.link.Linked, c.link.Old = nil, false, false
		c.mu.Unlock()
		c.host.SetSecure("")
	}()
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for in := bufio.NewScanner(conn); in.Scan(); {
			var m service.ToCore
			if json.Unmarshal(in.Bytes(), &m) != nil {
				return
			}
			c.mu.Lock()
			c.link.Linked, c.link.Old = true, m.Version != about.Version
			c.mu.Unlock()
			c.host.SetSecure(m.ID)
		}
	}()
	c.linkChanged()
	for {
		select {
		case <-gone:
			return
		case <-c.link.changed:
			if service.Tell(conn, c.forService()) != nil {
				return
			}
		}
	}
}

// linkQuit has the service keep everyone out until VView is opened again.
func (c *core) linkQuit() {
	c.mu.Lock()
	conn := c.link.conn
	c.mu.Unlock()
	if conn != nil {
		m := c.forService()
		m.Quit = true
		service.Tell(conn, m)
	}
}

// secureScreens installs or removes the service. Windows asks for an
// administrator first.
func (c *core) secureScreens(install bool) error {
	args, failed := []string{"--role=uninstall"}, errors.New("Không gỡ được dịch vụ")
	if install {
		me, err := service.Me()
		if err != nil {
			return err
		}
		args, failed = []string{"--role=install", "--owner=" + me}, errors.New("Không cài được dịch vụ")
	}
	err := service.Elevated(args...)
	st := service.Status()
	c.mu.Lock()
	c.link.State = st
	c.mu.Unlock()
	if err != nil && err != service.ErrCancelled {
		log.Printf("service: %v", err)
		return failed
	}
	return err
}
