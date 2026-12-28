package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"vview/internal/about"
	"vview/internal/core"
	"vview/internal/supervise"
	"vview/internal/x11"
)

func dataDir() string {
	if d := os.Getenv("VVIEW_DATA_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "VView")
	}
	d, err := os.UserHomeDir()
	if err != nil {
		return "VView"
	}
	return filepath.Join(d, ".local/share/VView")
}

// special plays the parts that only Linux has, and says whether it did.
func special(role, _, dir string) bool {
	signal.Ignore(syscall.SIGHUP) // closing the terminal VView was started from
	if role == "" && len(os.Args) == 2 && os.Args[1] == "--check" {
		os.MkdirAll(dir, 0o700)
		check(dir)
		return true
	}
	return false
}

// claims are kept open for the life of the process.
var claims []*os.File

// claim locks a file. The lock goes when the process does, however it ends.
func claim(kind, dir string) bool {
	os.MkdirAll(dir, 0o700)
	f, err := os.OpenFile(filepath.Join(dir, kind+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return false
	}
	claims = append(claims, f)
	return true
}

func soon(f func() bool) bool {
	for range 40 {
		if f() {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

// The core listens at a socket in the data folder, which only its owner can
// open. It says its version, then does what it is asked for.
const (
	askShow  = "show"  // its window
	askLeave = "leave" // make room for another version
)

func socket(dir string) string { return filepath.Join(dir, "core.sock") }

func reach(dir string) (c net.Conn, ver version) {
	c, err := net.Dial("unix", socket(dir))
	if err != nil {
		return nil, 0
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		c.Close()
		return nil, 0
	}
	ver, _ = parseVersion(line)
	return c, ver
}

func listen(dir string, show, leave chan<- struct{}) error {
	os.Remove(socket(dir)) // whoever left it is gone: we have the lock
	l, err := net.Listen("unix", socket(dir))
	if err != nil {
		return err
	}
	os.Chmod(socket(dir), 0o600)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				fmt.Fprintln(c, about.Version)
				line, _ := bufio.NewReader(c).ReadString('\n')
				switch strings.TrimSpace(line) {
				case askShow:
					show <- struct{}{}
				case askLeave:
					leave <- struct{}{}
				}
			}()
		}
	}()
	return nil
}

// adopted is a core that another supervisor has started. Only a parent learns
// the exit code of a process, so the core leaves a file when it means to go.
type adopted struct {
	pid int
	dir string
}

func leftFile(dir string) string { return filepath.Join(dir, "core.left") }

func (a adopted) Wait() int {
	await(a.pid)
	if _, err := os.Stat(leftFile(a.dir)); err == nil {
		return supervise.ExitClean
	}
	return 1
}

// await returns when a process has ended.
func await(pid int) {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		for unix.Kill(pid, 0) == nil {
			time.Sleep(time.Second)
		}
		return
	}
	defer unix.Close(fd)
	for {
		if _, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, -1); !errors.Is(err, unix.EINTR) {
			return
		}
	}
}

func supervisor(dir string, hidden bool, adopt int) {
	if !claim("supervisor", dir) {
		if adopt != 0 || hidden || !makeRoom(dir) {
			return
		}
	}
	var first supervise.Proc
	if adopt != 0 {
		first = adopted{adopt, dir}
	}
	keep(dir, first, hidden)
}

// makeRoom has the VView that runs already show its window, or leave if it is
// an older one and the person agrees.
func makeRoom(dir string) bool {
	var c net.Conn
	var old version
	soon(func() bool { c, old = reach(dir); return c != nil })
	if c == nil {
		log.Print("another VView has the lock but does not answer")
		return false
	}
	defer func() { c.Close() }()
	mine, _ := parseVersion(about.Version)
	if old == 0 || old >= mine || !askReplace(dir, old, mine) {
		fmt.Fprintln(c, askShow)
		return false
	}
	c.Close() // it does not wait for as long as a person may think
	if c, _ = reach(dir); c != nil {
		fmt.Fprintln(c, askLeave)
	} else {
		c, _ = net.Pipe()
	}
	return soon(func() bool { return claim("supervisor", dir) })
}

func runCore(dir string, hidden, restarted bool) error {
	if !claim("core", dir) {
		return nil
	}
	os.Remove(leftFile(dir))
	show, leave := make(chan struct{}), make(chan struct{}, 8)
	// Without a screen there is nothing to do here; once the person signs out
	// it is time to go.
	if err := x11.Gone(func() { log.Print("the desktop is gone"); leave <- struct{}{} }); err != nil {
		log.Print(err)
		fmt.Fprintln(os.Stderr, "VView:", err)
		return nil
	}
	if err := listen(dir, show, leave); err != nil {
		log.Print(err)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	go func() { s := <-stop; log.Printf("told to stop: %v", s); leave <- struct{}{} }()
	go guardParent()
	return core.Run(core.Options{Dir: dir, Hidden: hidden, Restarted: restarted, ShowEvent: show, Leave: leave,
		Left: func() { os.Remove(socket(dir)); os.WriteFile(leftFile(dir), nil, 0o600) }})
}

// guardParent replaces the supervisor if someone ends it, so that no single
// process can be stopped without VView coming back.
func guardParent() {
	await(os.Getppid())
	for {
		log.Print("supervisor stopped, starting another")
		time.Sleep(time.Second)
		c, err := self("--role=supervisor", fmt.Sprintf("--adopt=%d", os.Getpid()), "--hidden")
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) { // VView was uninstalled
				log.Print(err)
			}
			return
		}
		c.Wait()
	}
}
