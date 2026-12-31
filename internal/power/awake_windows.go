package power

import (
	"log"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var pSetThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// StayAwake keeps the machine from going to sleep by itself until the returned
// function is called. People can still send it to sleep.
func StayAwake() (release func()) {
	const continuous, system = 0x80000000, 0x1
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread() // the wish belongs to a thread
		defer runtime.UnlockOSThread()
		if r, _, err := pSetThreadExecutionState.Call(continuous | system); r == 0 {
			log.Printf("staying awake: %v", err)
		}
		<-done
		pSetThreadExecutionState.Call(continuous)
	}()
	log.Print("staying awake")
	return func() {
		close(done)
		log.Print("may sleep again")
	}
}

// Working says whether a GitHub Actions runner is in the middle of a job.
func Working() bool {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "Runner.Worker.exe") {
			return true
		}
	}
	return false
}
