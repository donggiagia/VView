package core

import (
	"context"
	"io"
	"log"
	"time"

	"vview/internal/i18n"
	"vview/internal/proto"
	"vview/internal/session"
	"vview/internal/ui"
)

// talk is what the chat window shows on the machine being controlled. It is
// kept only until the session is over and the window closed.
type talk struct {
	win   *child
	with  string // ID of the other machine
	items []session.Item
	v     int // changes with every change
}

// said is called for every message and every step of a file.
func (c *core) said(it session.Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.talk.v++
	for i := range c.talk.items {
		if c.talk.items[i].ID == it.ID {
			agreed := c.talk.items[i].State == session.FileAsking && it.State == session.FileMoving
			c.talk.items[i] = it
			if agreed && !it.Mine {
				go c.openChat(true)
			}
			return
		}
	}
	c.talk.items = append(c.talk.items, it)
	if !it.Mine && it.Name == "" { // about a file there is a question first
		go c.openChat(true)
	}
}

func (c *core) talkChanged(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.talk.v++
	if id != "" && id != c.talk.with {
		c.talk.with, c.talk.items = id, nil
	}
	if id != "" {
		return
	}
	if !c.talk.win.alive() {
		c.talk.items = nil
		return
	}
	// A tab alone says nothing about the end, so it goes, but not when the
	// other machine only lost the connection for a moment.
	win := c.talk.win
	time.AfterFunc(10*time.Second, func() {
		if c.host.Active() == "" {
			win.tell("ended")
		}
	})
}

// openChat shows the chat window. quiet leaves the keyboard where it is: the
// person in control may be typing into another window here.
func (c *core) openChat(quiet bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.talk.win.alive() {
		c.talk.win.tell(map[bool]string{true: "raise", false: "show"}[quiet])
		return
	}
	k, err := spawn("window", windowInit{Dir: c.opt.Dir, Lang: i18n.Current(), Window: ui.WindowOptions{Title: "VView – Chat", URL: c.local.URL("chat.html"),
		W: 330, H: 460, Corner: true, Quiet: quiet}})
	if err != nil {
		log.Printf("chat window: %v", err)
		return
	}
	c.talk.win = k
	go func() {
		<-k.done
		active := c.host.Active()
		c.mu.Lock()
		defer c.mu.Unlock()
		if active == "" && c.talk.win == k {
			c.talk.items = nil
			c.talk.v++
		}
	}()
}

type talkState struct {
	V      int            `json:"v"`
	With   string         `json:"with"`
	Active bool           `json:"active"`
	Items  []session.Item `json:"items"`
	Lang   string         `json:"lang"`
}

func (c *core) talkAPI() {
	ui.JSON(c.local, "/api/talk", func(in struct{ V int }) (any, error) {
		active := c.host.Active() != ""
		c.mu.Lock()
		defer c.mu.Unlock()
		if in.V == c.talk.v {
			return map[string]int{"v": in.V}, nil
		}
		return talkState{c.talk.v, proto.FormatID(c.talk.with), active, append([]session.Item{}, c.talk.items...), i18n.Current()}, nil
	})
	ui.JSON(c.local, "/api/tuck", func(in struct{ Away bool }) (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.talk.win.tell(map[bool]string{true: "tuck", false: "untuck"}[in.Away])
		return nil, nil
	})
	ui.JSON(c.local, "/api/say", func(in struct{ Text string }) (any, error) { return nil, c.host.Chat(in.Text) })
	ui.JSON(c.local, "/api/cancel", func(in struct{ ID int64 }) (any, error) { c.host.CancelFile(in.ID); return nil, nil })
	ui.JSON(c.local, "/api/folder", func(in struct{ ID int64 }) (any, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, it := range c.talk.items {
			if it.ID == in.ID {
				return nil, reveal(it.Path)
			}
		}
		return nil, reveal("")
	})
	ui.JSON(c.local, "/api/chat", func(struct{}) (any, error) { c.openChat(false); return nil, nil })
	ui.Upload(c.local, "/api/upload", func(ctx context.Context, name string, size int64, r io.Reader) error {
		return c.host.SendFile(ctx, name, size, r)
	})
}
