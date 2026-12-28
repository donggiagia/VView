// Package service is the part of VView that runs as Windows itself. It is
// optional, installed by an administrator, and exists because Windows shows
// its sign-in, lock and UAC screens to nothing less.
//
// It serves one person, its owner: the one who installed it. Their VView tells
// it over a named pipe which password holds and who is in control. It never
// shows the session of anyone else who signs in at the machine.
package service

import (
	"encoding/json"
	"errors"
	"net"
)

// State of the service on this machine.
type State struct {
	Installed bool `json:"installed"`
	Running   bool `json:"running"`
}

// ErrCancelled means the person said no to Windows' question.
var ErrCancelled = errors.New("Đã hủy")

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

// ErrImpostor means something else answers under the service's name.
var ErrImpostor = errors.New("the pipe does not belong to Windows")

// Tell sends one message either way.
func Tell(c net.Conn, m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = c.Write(append(b, '\n'))
	return err
}
