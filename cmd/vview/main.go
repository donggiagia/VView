// Command vview shares and controls screens. One executable plays every
// role: a supervisor, the core it keeps alive, and one process per window.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"

	"vview/internal/core"
	"vview/internal/report"
	"vview/internal/secret"
	"vview/internal/supervise"
	"vview/internal/ui"
)

func init() { runtime.LockOSThread() } // windows and the tray need the main thread

func openLog(dir string) {
	w, err := report.OpenLog(dir)
	if err != nil {
		return
	}
	log.SetOutput(w)
	debug.SetCrashOutput(w.File(), debug.CrashOptions{})
}

var checking bool // instead of running, on Linux

func main() {
	role := flag.String("role", "", "internal")
	hidden := flag.Bool("hidden", false, "start in the notification area")
	restarted := flag.Bool("restarted", false, "internal")
	adopt := flag.Int("adopt", 0, "internal")
	owner := flag.String("owner", "", "internal")
	if runtime.GOOS == "linux" {
		flag.BoolVar(&checking, "check", false, "try everything VView needs from this system and write down the result")
	}
	flag.Parse()
	ui.PrepareProcess()
	dir := dataDir()
	if special(*role, *owner, dir) {
		return
	}
	openLog(dir)
	log.SetPrefix(fmt.Sprintf("[%s %d] ", map[bool]string{true: "main", false: *role}[*role == ""], os.Getpid()))

	var err error
	switch *role {
	case "core":
		err = runCore(dir, *hidden, *restarted)
	case "window":
		err = core.RunWindow()
	case "save":
		err = core.RunSave()
	case "viewer":
		err = core.RunViewer()
	default:
		supervisor(dir, *hidden, *adopt)
	}
	if err != nil {
		log.Print(err)
		if err == ui.ErrNoWebView {
			ui.Alert(err.Error())
		}
		os.Exit(1)
	}
}

type command struct{ *exec.Cmd }

func (c command) Wait() int {
	c.Cmd.Wait()
	return c.ProcessState.ExitCode()
}

func self(args ...string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	c := exec.Command(exe, args...)
	return c, c.Start()
}

// keep starts the core and starts it again whenever it crashes. first is one
// already running, or nil.
func keep(dir string, first supervise.Proc, hidden bool) {
	again := first != nil
	supervise.Run(context.Background(), first, func() (supervise.Proc, error) {
		args := []string{"--role=core", fmt.Sprintf("--hidden=%v", hidden || again), fmt.Sprintf("--restarted=%v", again)}
		again = true
		c, err := self(args...)
		if err != nil {
			return nil, err
		}
		return command{c}, nil
	}, func() bool {
		st, err := secret.Open(dir)
		return err != nil || st.Settings().RestartOnCrash
	})
}
