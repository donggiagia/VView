package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"

	"vview/internal/audio"
	"vview/internal/clip"
	"vview/internal/core"
	"vview/internal/desktop"
	"vview/internal/input"
	"vview/internal/power"
	"vview/internal/report"
	"vview/internal/screen"
	"vview/internal/ui"
	"vview/internal/x11"
)

// check tries everything VView needs from this system, for someone setting it
// up or asking for help. It leaves the settings, the clipboard and whatever
// runs as they are, and may run beside VView.
func check(dir string) {
	openLog(dir)
	log.SetPrefix("[check] ")
	fmt.Println("VView: checking, about 20 seconds. A small window opens for a moment.")
	var parts []report.Part
	add := func(title string, f func() []string) {
		lines := f()
		parts = append(parts, report.Part{Title: "Check: " + title, Lines: lines})
		fmt.Printf("\n%s\n  %s\n", title, report.Clean(strings.Join(lines, "\n  ")))
	}
	add("screen", checkScreen)
	add("mouse and keyboard", checkInput)
	add("clipboard", checkClip)
	add("sound", checkSound)
	add("desktop", checkDesktop)
	add("window", func() []string {
		lines, err := ui.Check()
		if err != nil {
			return []string{failed(err)}
		}
		return lines
	})
	add("network", func() []string { return core.Network(dir) })

	at, err := os.Getwd()
	if err != nil {
		at = dir
	}
	path, err := report.Save(at, "", parts, dir)
	if err != nil {
		path, err = report.Save(dir, "", parts, dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "\nThe result could not be written:", err)
		os.Exit(1)
	}
	fmt.Println("\nWritten to", path)
	all := fmt.Sprint(parts)
	if strings.Contains(all, "FAILED") {
		fmt.Println("Something FAILED. Please send that file.")
		os.Exit(1)
	}
	fmt.Println("Everything works.")
}

func failed(err error) string { return "FAILED: " + err.Error() }

func result(name string, err error) string {
	if err != nil {
		return name + ": " + failed(err)
	}
	return name + ": ok"
}

func checkScreen() []string {
	out := core.Screens()
	s, err := screen.New()
	if err != nil {
		return []string{failed(err)}
	}
	defer s.Close()
	const n = 20
	var took time.Duration
	colours := map[uint32]bool{}
	for range n {
		began := time.Now()
		img, err := s.Grab()
		if err != nil {
			return append(out, failed(err))
		}
		took += time.Since(began)
		for i := 0; i+4 <= len(img.Pix) && len(colours) < 1000; i += 4 * 97 {
			colours[uint32(img.Pix[i])<<16|uint32(img.Pix[i+1])<<8|uint32(img.Pix[i+2])] = true
		}
	}
	out = append(out, fmt.Sprintf("one picture takes %.1f ms, at least %d colours, pointer %q", float64(took.Microseconds())/n/1000, len(colours), s.Cursor()))
	if d, ok := s.(interface{ Detail() string }); ok {
		out = append(out, d.Detail())
	}
	if len(colours) < 2 {
		why := "FAILED: the picture has a single colour"
		if os.Getenv("XDG_SESSION_TYPE") == "wayland" {
			why += "; this desktop uses Wayland, choose an X11 or Xorg session when signing in"
		}
		out = append(out, why)
	}
	return out
}

// checkInput moves the pointer by a few pixels and puts it back, and presses
// Shift, which does nothing by itself.
func checkInput() []string {
	s, err := screen.New()
	if err != nil {
		return []string{failed(err)}
	}
	defer s.Close()
	c, err := x11.Open()
	if err != nil {
		return []string{failed(err)}
	}
	defer c.Close()
	_, m := s.Current()
	where := func() (int, int) {
		r, err := xproto.QueryPointer(c.Conn, c.Screen.Root).Reply()
		if err != nil {
			return -1, -1
		}
		return int(r.RootX), int(r.RootY)
	}
	keys := input.System()
	move := func(x, y int) error {
		return keys.Apply(input.Event{T: input.Move, X: float64(x-m.X) / float64(max(m.W-1, 1)), Y: float64(y-m.Y) / float64(max(m.H-1, 1))}, m)
	}
	x, y := where()
	tx, ty := m.X+m.W/2, m.Y+m.H/2
	if x == tx && y == ty {
		tx += 40
	}
	if err := move(tx, ty); err != nil {
		return []string{failed(err)}
	}
	time.Sleep(50 * time.Millisecond)
	nx, ny := where()
	move(x, y)
	out := []string{"pointer: ok"}
	if nx != tx || ny != ty {
		out[0] = fmt.Sprintf("pointer: FAILED: sent to %d,%d, found at %d,%d", tx, ty, nx, ny)
	}
	held := func() bool {
		r, err := xproto.QueryPointer(c.Conn, c.Screen.Root).Reply()
		return err == nil && r.Mask&xproto.ModMaskShift != 0
	}
	err = keys.Apply(input.Event{T: input.Key, Code: "ShiftLeft", Down: true}, m)
	time.Sleep(50 * time.Millisecond)
	down := held()
	keys.Apply(input.Event{T: input.Key, Code: "ShiftLeft"}, m)
	time.Sleep(50 * time.Millisecond)
	if err == nil && (!down || held()) {
		err = fmt.Errorf("Shift down %v, up again %v", down, !held())
	}
	return append(out, result("keyboard", err))
}

func checkClip() []string {
	_, err := clip.System().Get() // what it holds is nobody's business
	return []string{result("reading", err)}
}

func checkSound() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	n := 0
	err := audio.Capture(ctx, func([]int16) { n++ })
	return []string{result("listening", err), fmt.Sprintf("heard %d ms of sound in 2 s", n*1000*audio.PacketFrames/48000)}
}

func checkDesktop() (out []string) {
	bus, err := dbus.ConnectSessionBus()
	out = append(out, result("session bus", err))
	if err == nil {
		defer bus.Close()
		v, err := bus.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher").GetProperty("org.kde.StatusNotifierWatcher.IsStatusNotifierHostRegistered")
		if host, _ := v.Value().(bool); err != nil || !host {
			out = append(out, fmt.Sprintf("tray: nothing here shows icons (%v)", err))
		} else {
			out = append(out, "tray: ok")
		}
		var name, vendor, version, spec string
		err = bus.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").
			Call("org.freedesktop.Notifications.GetServerInformation", 0).Store(&name, &vendor, &version, &spec)
		out = append(out, result("notifications ("+name+" "+version+")", err))
	}
	on, err := desktop.Wallpaper()
	out = append(out, result(fmt.Sprintf("background picture (shown %v)", on), err))
	if err := power.Allowed(); err != nil {
		out = append(out, "restart: not allowed ("+err.Error()+")")
	} else {
		out = append(out, "restart: ok")
	}
	for _, p := range []string{"xdg-open", "parec"} {
		_, err := exec.LookPath(p)
		out = append(out, result(p, err))
	}
	return out
}
