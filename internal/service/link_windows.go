// Package service is the part of VView that runs as Windows itself. It is
// optional, installed by an administrator, and exists because Windows shows
// its sign-in, lock and UAC screens to nothing less.
//
// It serves one person, its owner: the one who installed it. Their VView tells
// it over a named pipe which password holds and who is in control. It never
// shows the session of anyone else who signs in at the machine.
package service

import (
	"context"
	"encoding/json"
	"errors"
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

// FromCore is what the owner's VView says, always in full.
type FromCore struct {
	Key      []byte `json:"key"` // of the main ID, for when nobody is signed in
	Server   string `json:"server"`
	Password string `json:"password"`
	Lang     string `json:"lang"`
	Active   string `json:"active,omitempty"` // the ID in control now
	Quit     bool   `json:"quit,omitempty"`   // closed on purpose: nobody gets in
}

// ToCore is the answer.
type ToCore struct {
	ID      string `json:"id"` // where the secure screens are, while they are
	Version string `json:"version"`
}

func pipeRights(maker, owner string) string {
	return "O:" + maker + "G:" + maker + "D:P(D;;GA;;;NU)(A;;GA;;;" + maker + ")(A;;0x12019b;;;" + owner + ")"
}

// ErrImpostor means something else answers under the service's name.
var ErrImpostor = errors.New("the pipe does not belong to Windows")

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

// Tell sends one message either way.
func Tell(c net.Conn, m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = c.Write(append(b, '\n'))
	return err
}

const maxLine = 16 << 10
