package service

import (
	"context"
	"net"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const (
	// Name of the Windows service.
	Name     = "VView"
	pipeName = `\\.\pipe\VView-service`
	// Reading and writing, but not adding instances of the pipe.
	pipeAccess = 0x12019b
)

func pipeRights(maker, owner string) string {
	return "O:" + maker + "G:" + maker + "D:P(D;;GA;;;NU)(A;;GA;;;" + maker + ")(A;;0x12019b;;;" + owner + ")"
}

// Dial reaches the service. What is sent there includes the password, so the
// pipe has to be the system's own.
func Dial(ctx context.Context) (net.Conn, error) {
	return dial(ctx, pipeName, func(s *windows.SID) bool { return s.IsWellKnown(windows.WinLocalSystemSid) })
}

func dial(ctx context.Context, name string, trusted func(*windows.SID) bool) (net.Conn, error) {
	c, err := winio.DialPipeAccessImpLevel(ctx, name, pipeAccess, winio.PipeImpLevelIdentification)
	if err != nil {
		return nil, err
	}
	h, ok := c.(interface{ Fd() uintptr })
	if !ok {
		c.Close()
		return nil, ErrImpostor
	}
	sd, err := windows.GetSecurityInfo(windows.Handle(h.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err == nil {
		if owner, _, e := sd.Owner(); e == nil && owner != nil && trusted(owner) {
			return c, nil
		}
	}
	c.Close()
	return nil, ErrImpostor
}

const maxLine = 16 << 10
