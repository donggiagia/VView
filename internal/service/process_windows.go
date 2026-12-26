package service

import (
	"bufio"
	"encoding/json"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// process is a running agent.
type process struct {
	h       windows.Handle
	job     windows.Handle
	*outbox // orders
	reports chan report
}

// systemTokenIn is our own token, moved to the session people see.
func systemTokenIn(session uint32) (windows.Token, error) {
	var own, t windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &own); err != nil {
		return 0, err
	}
	defer own.Close()
	if err := windows.DuplicateTokenEx(own, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &t); err != nil {
		return 0, err
	}
	if err := windows.SetTokenInformation(t, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		t.Close()
		return 0, err
	}
	return t, nil
}

func startAgent(exe string, session uint32) (*process, error) {
	t, err := systemTokenIn(session)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	return start(exe, t)
}

// start runs the agent with a token of our making, or as ourselves if 0.
func start(exe string, t windows.Token) (*process, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	defer inR.Close()
	defer outW.Close()
	fail := func(err error) (*process, error) {
		inW.Close()
		outR.Close()
		return nil, err
	}
	give := []windows.Handle{windows.Handle(inR.Fd()), windows.Handle(outW.Fd())}
	for _, h := range give {
		if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return fail(err)
		}
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail(err)
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&give[0]), uintptr(len(give))*unsafe.Sizeof(give[0])); err != nil {
		return fail(err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop, _ = windows.UTF16PtrFromString(`winsta0\default`)
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput = give[0], give[1]
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{exe, "--role=agent"}))
	if err != nil {
		return fail(err)
	}
	app, _ := windows.UTF16PtrFromString(exe)

	// The agent ends with the service, whatever happens to the service.
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fail(err)
	}
	limit := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit))); err != nil {
		windows.CloseHandle(job)
		return fail(err)
	}
	var pi windows.ProcessInformation
	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT
	if t == 0 {
		err = windows.CreateProcess(app, line, nil, nil, true, flags, nil, nil, &si.StartupInfo, &pi)
	} else {
		err = windows.CreateProcessAsUser(t, app, line, nil, nil, true, flags, nil, nil, &si.StartupInfo, &pi)
	}
	if err != nil {
		windows.CloseHandle(job)
		return fail(err)
	}
	defer windows.CloseHandle(pi.Thread)
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(job)
		return fail(err)
	}
	windows.ResumeThread(pi.Thread)
	p := &process{h: pi.Process, job: job, outbox: newOutbox(inW), reports: make(chan report, 16)}
	go func() {
		defer outR.Close()
		s := bufio.NewScanner(outR)
		for s.Scan() {
			var r report
			if json.Unmarshal(s.Bytes(), &r) == nil {
				p.reports <- r
			}
		}
		close(p.reports) // the agent is gone
	}()
	return p, nil
}

// end lets the agent finish, but not for long. reports must be drained.
func (p *process) end() {
	p.close()
	go func() {
		for range p.reports {
		}
	}()
	windows.WaitForSingleObject(p.h, uint32(2*time.Second/time.Millisecond))
	windows.CloseHandle(p.job)
	windows.CloseHandle(p.h)
}

const policyKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`

var pSendSAS = windows.NewLazySystemDLL("sas.dll").NewProc("SendSAS")

// pressSAS presses Ctrl+Alt+Del. Windows takes that from a service only where
// a policy says so; where none is set, it is set for this one moment. A
// policy that says no is left alone.
func pressSAS() error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, policyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	const value = "SoftwareSASGeneration"
	switch v, _, err := k.GetIntegerValue(value); {
	case err == registry.ErrNotExist:
		if err := k.SetDWordValue(value, 1); err != nil {
			return err
		}
		defer k.DeleteValue(value)
	case err != nil:
		return err
	case v&1 == 0:
		return errSAS
	}
	if err := pSendSAS.Find(); err != nil {
		return err
	}
	pSendSAS.Call(0)
	time.Sleep(200 * time.Millisecond) // Windows looks at the policy meanwhile
	return nil
}
