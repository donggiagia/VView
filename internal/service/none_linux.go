package service

import (
	"context"
	"errors"
	"net"
)

// Linux needs no such service yet: the lock screens of X11 desktops are
// windows like any other, and the sign-in screen is not reached.

var errNone = errors.New("no service on Linux")

// Status says that there is none.
func Status() State { return State{} }

// Dial fails.
func Dial(context.Context) (net.Conn, error) { return nil, errNone }

// DataDir fails.
func DataDir() (string, error) { return "", errNone }

// Elevated fails.
func Elevated(...string) error { return errNone }

// Me fails.
func Me() (string, error) { return "", errNone }
