package report

import (
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// field is the value of "name=value" or "name : value" in a file.
func field(file, name string) string {
	b, _ := os.ReadFile(file)
	for l := range strings.Lines(string(b)) {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			k, v, _ = strings.Cut(l, ":")
		}
		if strings.TrimSpace(k) == name {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}

func system() []string {
	var u unix.Utsname
	unix.Uname(&u)
	var i unix.Sysinfo_t
	unix.Sysinfo(&i)
	env := func(n string) string { return n + "=" + os.Getenv(n) }
	return []string{
		"linux: " + field("/etc/os-release", "PRETTY_NAME") + ", kernel " + unix.ByteSliceToString(u.Release[:]),
		"desktop: " + strings.Join([]string{env("XDG_CURRENT_DESKTOP"), env("XDG_SESSION_TYPE"), env("DISPLAY"), env("WAYLAND_DISPLAY"), env("LANG")}, " "),
		"processor: " + field("/proc/cpuinfo", "model name"),
		"memory: " + field("/proc/meminfo", "MemTotal") + ", " + field("/proc/meminfo", "MemAvailable") + " free",
		fmt.Sprintf("up for: %v", (time.Duration(i.Uptime) * time.Second).Round(time.Minute)),
	}
}
