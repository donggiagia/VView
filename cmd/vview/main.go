// Command vview shares and controls screens. One executable plays every
// role: a supervisor, the core it keeps alive, and one process per window.
package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"vview/internal/core"
	"vview/internal/secret"
	"vview/internal/service"
	"vview/internal/supervise"
	"vview/internal/ui"
)

func init() { runtime.LockOSThread() } // windows and the tray need the main thread

func dataDir() string {
	if d := os.Getenv("VVIEW_DATA_DIR"); d != "" {
		return d
	}
	d, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "VView")
}

// objectName gives each data folder its own set of names, so that two
// separate copies can run side by side.
func objectName(kind, dir string) *uint16 {
	h := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dir))))
	p, _ := windows.UTF16PtrFromString(fmt.Sprintf(`Local\VView-%s-%x`, kind, h[:8]))
	return p
}

// claim takes a named mutex for the life of the process.
func claim(kind, dir string) bool {
	h, err := windows.CreateMutex(nil, false, objectName(kind, dir))
	if err == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(h)
		return false
	}
	return err == nil
}

// vacant reports whether nobody has claimed a name.
func vacant(kind, dir string) bool {
	h, err := windows.CreateMutex(nil, false, objectName(kind, dir))
	if h != 0 {
		windows.CloseHandle(h)
	}
	return err == nil
}

func showEvent(dir string) windows.Handle {
	h, _ := windows.CreateEvent(nil, 0, 0, objectName("show", dir))
	return h
}

func openLog(dir string) {
	os.MkdirAll(dir, 0o700)
	name := filepath.Join(dir, "vview.log")
	if st, err := os.Stat(name); err == nil && st.Size() > 1<<20 {
		os.Rename(name, name+".old")
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	debug.SetCrashOutput(f, debug.CrashOptions{})
}

func main() {
	role := flag.String("role", "", "internal")
	hidden := flag.Bool("hidden", false, "start in the notification area")
	restarted := flag.Bool("restarted", false, "internal")
	adopt := flag.Int("adopt", 0, "internal")
	owner := flag.String("owner", "", "internal")
	flag.Parse()
	ui.PrepareProcess()
	dir := dataDir()
	switch *role {
	case "install", "uninstall", "service", "agent":
		runService(*role, *owner)
		return
	case "remove":
		remove(dir) // which may delete the log as well
		return
	}
	openLog(dir)
	if *role == "" && isSetup() {
		log.SetPrefix("[setup] ")
		install(dir)
		return
	}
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

// runService plays the parts that run with full rights. They take nothing
// from the folders and settings of whoever started them.
func runService(role, owner string) {
	dir, err := service.DataDir()
	switch {
	case err != nil:
	case role == "install":
		if err = service.Install(owner); err != nil {
			openLog(dir)
		}
	case role == "uninstall":
		err = service.Uninstall()
	default:
		openLog(dir)
		log.SetPrefix(fmt.Sprintf("[%s %d] ", role, os.Getpid()))
		if role == "service" {
			err = service.Run(dir)
		} else {
			err = service.RunAgent()
		}
	}
	if err != nil {
		log.Printf("%s: %v", role, err)
		os.Exit(1)
	}
}

type process struct{ h windows.Handle }

func (p process) Wait() int {
	windows.WaitForSingleObject(p.h, windows.INFINITE)
	var code uint32
	windows.GetExitCodeProcess(p.h, &code)
	windows.CloseHandle(p.h)
	return int(code)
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

func supervisor(dir string, hidden bool, adopt int) {
	ev := showEvent(dir)
	mine, asked := claim("supervisor", dir), false
	if !mine && adopt == 0 && !hidden {
		mine, asked = replaceOlder(dir)
	}
	if !mine {
		if adopt == 0 && !hidden {
			if ev == 0 && !asked {
				ui.Alert("VView đang chạy với quyền quản trị. Mở cửa sổ của nó từ biểu tượng VView ở khay hệ thống")
			}
			// Already running: ask it for its window.
			allow := windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")
			allow.Call(^uintptr(0))
			windows.SetEvent(ev)
		}
		return
	}
	var first supervise.Proc
	if adopt != 0 {
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(adopt))
		if err == nil {
			first = process{h}
		}
	}
	again := adopt != 0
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

func runCore(dir string, hidden, restarted bool) error {
	if !claim("core", dir) {
		return nil
	}
	go guardParent(dir)
	show := make(chan struct{})
	ev := showEvent(dir)
	go func() {
		for {
			if r, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil || r != windows.WAIT_OBJECT_0 {
				return
			}
			show <- struct{}{}
		}
	}()
	return core.Run(core.Options{Dir: dir, Hidden: hidden, Restarted: restarted, ShowEvent: show})
}

// guardParent replaces the supervisor if someone ends it, so that no single
// process can be stopped without VView coming back.
func guardParent(dir string) {
	pid := uint32(os.Getppid())
	for {
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
		if err == nil {
			windows.WaitForSingleObject(h, windows.INFINITE)
			windows.CloseHandle(h)
		}
		log.Print("supervisor stopped, starting another")
		time.Sleep(time.Second)
		c, err := self("--role=supervisor", fmt.Sprintf("--adopt=%d", os.Getpid()), "--hidden")
		if err != nil {
			log.Print(err)
			return
		}
		pid = uint32(c.Process.Pid)
		go c.Wait()
	}
}
