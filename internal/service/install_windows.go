package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const paramsKey = `SYSTEM\CurrentControlSet\Services\` + Name + `\Parameters`

// folder is where the service lives. Only administrators can write there.
func folder() (string, error) {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	return filepath.Join(d, "VView"), err
}

// DataDir is where the service keeps its files, closed to everyone else.
func DataDir() (string, error) {
	d, err := folder()
	return filepath.Join(d, "service"), err
}

// Owner is the person the service works for.
func Owner() (*windows.SID, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, paramsKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("Owner")
	if err != nil {
		return nil, err
	}
	return person(v)
}

// person takes the SID of a user account, and nothing wider such as Everyone.
func person(s string) (*windows.SID, error) {
	sid, err := windows.StringToSid(s)
	if err != nil {
		return nil, err
	}
	var name, domain [256]uint16
	n, d, use := uint32(len(name)), uint32(len(domain)), uint32(0)
	if err := windows.LookupAccountSid(nil, sid, &name[0], &n, &domain[0], &d, &use); err != nil {
		return nil, err
	}
	if use != windows.SidTypeUser {
		return nil, errors.New("not a user account")
	}
	return sid, nil
}

// State of the service on this machine.
type State struct {
	Installed bool `json:"installed"`
	Running   bool `json:"running"`
}

// Status needs no special rights.
func Status() (s State) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return
	}
	defer windows.CloseServiceHandle(m)
	name, _ := windows.UTF16PtrFromString(Name)
	h, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return
	}
	defer windows.CloseServiceHandle(h)
	s.Installed = true
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(h, &st) == nil {
		s.Running = st.CurrentState == windows.SERVICE_RUNNING
	}
	return
}

func stop(s *mgr.Service) error {
	st, err := s.Control(svc.Stop)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return err
	}
	for end := time.Now().Add(15 * time.Second); err == nil && st.State != svc.Stopped; st, err = s.Query() {
		if time.Now().After(end) {
			return errors.New("the service does not stop")
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// Install puts the service in place, or replaces it. It needs an administrator.
func Install(owner string) error {
	sid, err := person(owner)
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err == nil {
		defer s.Close()
		if err := stop(s); err != nil {
			return err
		}
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	dir, err := folder()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data := filepath.Join(dir, "service")
	if was, err := Owner(); err != nil || !was.Equals(sid) {
		if err := os.RemoveAll(data); err != nil { // someone else's password
			return err
		}
	}
	if err := closedFolder(data); err != nil {
		return err
	}
	exe := filepath.Join(dir, "vview.exe")
	if err := copySelf(exe); err != nil {
		return err
	}
	if s == nil {
		s, err = m.CreateService(Name, exe, mgr.Config{StartType: mgr.StartAutomatic, DisplayName: "VView",
			Description: "Lets VView control the sign-in, lock and UAC screens of this computer. Remove it from within VView."}, "--role=service")
		if err != nil {
			return err
		}
		defer s.Close()
	}
	again := []mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 3 * time.Second}}
	if err := s.SetRecoveryActions(append(again, again[0], again[0]), 24*60*60); err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, paramsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("Owner", sid.String()); err != nil {
		return err
	}
	return s.Start()
}

// closedFolder makes a folder only Windows and administrators can look into.
func closedFolder(dir string) error {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if err := windows.CreateDirectory(p, &sa); err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func copySelf(to string) error {
	from, err := os.Executable()
	if err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	for i := 0; ; i++ { // a process that just ended may hold the old file a moment longer
		if err = os.Rename(tmp, to); err == nil || i == 20 {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Uninstall takes everything away again.
func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err == nil {
		defer s.Close()
		if err := stop(s); err != nil {
			return err
		}
		if err := s.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return err
		}
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	dir, err := folder()
	if err != nil {
		return err
	}
	for _, f := range []string{"service", "vview.exe", "vview.exe.new"} {
		p := filepath.Join(dir, f)
		for i := 0; i < 20 && os.RemoveAll(p) != nil; i++ {
			time.Sleep(200 * time.Millisecond)
		}
		if _, err := os.Stat(p); err == nil { // still in use: gone after a restart
			w, _ := windows.UTF16PtrFromString(p)
			windows.MoveFileEx(w, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		}
	}
	os.Remove(dir) // stays if anything else is in it
	return nil
}

type shellExecuteInfo struct {
	size, mask            uint32
	hwnd                  uintptr
	verb, file, args, dir *uint16
	show                  int32
	inst, idList          uintptr
	class                 *uint16
	key                   uintptr
	hotKey                uint32
	icon                  uintptr
	process               windows.Handle
}

var pShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// ErrCancelled means the person said no to Windows' question.
var ErrCancelled = errors.New("Đã hủy")

var errFailed = errors.New("the elevated process failed")

// Elevated runs this program as administrator, which has Windows ask first,
// and waits for it.
func Elevated(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	runtime.LockOSThread() // what COM sets up belongs to a thread
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	str := func(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
	si := shellExecuteInfo{mask: 0x40 | 0x400, verb: str("runas"), file: str(exe), args: str(windows.ComposeCommandLine(args)),
		dir: str(filepath.Dir(exe)), show: windows.SW_HIDE} // keep the process handle, show no error box
	si.size = uint32(unsafe.Sizeof(si))
	if r, _, err := pShellExecuteEx.Call(uintptr(unsafe.Pointer(&si))); r == 0 {
		if err == windows.ERROR_CANCELLED {
			return ErrCancelled
		}
		return err
	}
	if si.process == 0 {
		return errFailed
	}
	defer windows.CloseHandle(si.process)
	if r, err := windows.WaitForSingleObject(si.process, uint32(2*time.Minute/time.Millisecond)); err != nil || r != windows.WAIT_OBJECT_0 {
		return errFailed
	}
	var code uint32
	if err := windows.GetExitCodeProcess(si.process, &code); err != nil || code != 0 {
		return errFailed
	}
	return nil
}

// Me is the SID of the person running this process.
func Me() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}
