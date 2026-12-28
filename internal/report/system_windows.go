package report

import (
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func value(k registry.Key, path, name string) string {
	h, err := registry.OpenKey(k, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer h.Close()
	if s, _, err := h.GetStringValue(name); err == nil {
		return s
	}
	if n, _, err := h.GetIntegerValue(name); err == nil {
		return fmt.Sprint(n)
	}
	return ""
}

func system() []string {
	const nt = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	v := windows.RtlGetVersion()
	var mem struct {
		size, load                                                 uint32
		total, avail, totalPage, availPage, totalV, availV, extend uint64
	}
	mem.size = uint32(unsafe.Sizeof(mem))
	windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&mem)))
	remote, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics").Call(0x1000) // SM_REMOTESESSION
	// Windows 11 still calls itself 10 here; the build number tells.
	out := []string{
		strings.TrimSpace(fmt.Sprintf("windows: %d.%d.%d.%s %s %s", v.MajorVersion, v.MinorVersion, v.BuildNumber,
			value(registry.LOCAL_MACHINE, nt, "UBR"), value(registry.LOCAL_MACHINE, nt, "EditionID"), value(registry.LOCAL_MACHINE, nt, "DisplayVersion"))),
		"processor: " + strings.TrimSpace(value(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")),
		fmt.Sprintf("memory: %d MB, %d MB free", mem.total>>20, mem.avail>>20),
		"up for: " + windows.DurationSinceBoot().Round(time.Minute).String(),
		fmt.Sprintf("administrator: %v, remote desktop: %v", windows.GetCurrentProcessToken().IsElevated(), remote != 0),
	}
	const web = `\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	w := value(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node`+web, "pv")
	if w == "" {
		w = value(registry.CURRENT_USER, `Software`+web, "pv")
	}
	return append(out, "WebView2: "+w)
}
