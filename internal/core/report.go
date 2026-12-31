package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"vview/internal/about"
	"vview/internal/files"
	"vview/internal/relay"
	"vview/internal/report"
	"vview/internal/screen"
	"vview/internal/secret"
	"vview/internal/service"
	"vview/internal/session"
)

// saveReport writes the file for whoever is asked for help, shows it in the
// file manager and tells the page its name.
func (c *core) saveReport() (any, error) {
	dir, err := files.Folder()
	if err != nil {
		log.Printf("report: %v", err)
		return nil, errors.New("Không lưu được tệp nhật ký")
	}
	logs := []string{c.opt.Dir}
	if d, err := service.DataDir(); err == nil {
		logs = append(logs, d)
	}
	path, err := report.Save(dir, c.store.ID(), []report.Part{c.about(), {Title: "Network now", Lines: Network(c.opt.Dir)}}, logs...)
	if err != nil {
		log.Printf("report: %v", err)
		return nil, errors.New("Không lưu được tệp nhật ký")
	}
	if err := reveal(path); err != nil {
		log.Printf("report: %v", err)
	}
	return map[string]string{"name": filepath.Base(path)}, nil
}

// about is the state of VView, without its secrets.
func (c *core) about() report.Part {
	s := c.state()
	p := report.Part{Title: "State", Lines: []string{
		"id: " + s.ID,
		fmt.Sprintf("online: %v, server: %s", s.Online, cmp.Or(s.Server, "none")),
		fmt.Sprintf("default password: %v, starts by itself: %v, restarts after a crash: %v, language: %s", s.IsDefault, s.Autostart, s.Restart, s.Lang),
		fmt.Sprintf("controlled now: %v, remembered machines: %d", s.Active != "", len(s.Peers)),
		fmt.Sprintf("service: installed %v, running %v, linked %v, of another version %v", s.Service.Installed, s.Service.Running, s.Service.Linked, s.Service.Old),
		fmt.Sprintf("server address built in: %v", about.DefaultServer != ""),
	}}
	return report.Part{Title: p.Title, Lines: append(p.Lines, Screens()...)}
}

// Network tries the server and the internet as they are now.
func Network(dir string) []string {
	server := about.DefaultServer
	if st, err := secret.Open(dir); err == nil && st.Settings().Server != "" {
		server = st.Settings().Server
	}
	way := make(chan string)
	go func() { way <- "addresses: " + session.Probe() }()
	line := "server: none set"
	if server != "" {
		if d, err := relay.Probe(context.Background(), server); err != nil {
			line = "server (" + serverKind(server) + "): FAILED: " + err.Error()
		} else {
			line = "server (" + serverKind(server) + "): answers in " + d.Round(time.Millisecond).String()
		}
	}
	return []string{line, <-way}
}

// Screens describes the monitors.
func Screens() []string {
	src, err := screen.New()
	if err != nil {
		return []string{"screen: " + err.Error()}
	}
	defer src.Close()
	var out []string
	for i, m := range src.Monitors() {
		out = append(out, fmt.Sprintf("monitor %d: %dx%d at %d,%d, main %v", i+1, m.W, m.H, m.X, m.Y, m.Primary))
	}
	return out
}
