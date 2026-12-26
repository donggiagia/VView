// Package proto defines the messages exchanged with the rendezvous server.
package proto

import (
	"crypto/ed25519"
	"errors"
	"strings"
)

const (
	RoleHost   = "host"
	RoleViewer = "viewer"

	// MaxMessage is the largest message the rendezvous server accepts.
	MaxMessage = 64 << 10

	authContext = "vview-auth-v1"
)

// Message types.
const (
	THello     = "hello"
	TChallenge = "challenge"
	TAuth      = "auth"
	TWelcome   = "welcome"
	TConnect   = "connect"
	TConnected = "connected"
	TIncoming  = "incoming"
	TRelay     = "relay"
	TClose     = "close"
	TTurn      = "turn"
	TError     = "error"
)

// Error codes carried in Msg.Err.
const (
	ErrOffline = "offline"
	ErrRate    = "rate"
	ErrAuth    = "auth"
	ErrBad     = "bad"
)

// ICE describes one STUN or TURN server.
type ICE struct {
	URLs []string `json:"urls"`
	User string   `json:"user,omitempty"`
	Pass string   `json:"pass,omitempty"`
}

// Msg is the single envelope used in both directions.
type Msg struct {
	Type   string `json:"t"`
	Role   string `json:"role,omitempty"`
	Pub    []byte `json:"pub,omitempty"`
	Nonce  []byte `json:"nonce,omitempty"`
	Sig    []byte `json:"sig,omitempty"`
	ID     string `json:"id,omitempty"`
	Target string `json:"target,omitempty"`
	SID    string `json:"sid,omitempty"`
	From   string `json:"from,omitempty"`
	Src    string `json:"src,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Err    string `json:"err,omitempty"`
	ICE    []ICE  `json:"ice,omitempty"`
}

// ErrInvalidID is returned for anything that is not nine digits.
var ErrInvalidID = errors.New("ID phải gồm 9 chữ số")

// ParseID accepts an ID as people type it, with spaces, dots or dashes.
func ParseID(s string) (string, error) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '\t' || r == '\u00a0' || r == '\r' || r == '\n':
		default:
			return "", ErrInvalidID
		}
	}
	if b.Len() != 9 {
		return "", ErrInvalidID
	}
	return b.String(), nil
}

// FormatID renders 123456789 as "123 456 789".
func FormatID(id string) string {
	if len(id) != 9 {
		return id
	}
	return id[:3] + " " + id[3:6] + " " + id[6:]
}

func authPayload(nonce []byte, role string) []byte {
	return append([]byte(authContext+"|"+role+"|"), nonce...)
}

// SignAuth answers a server challenge.
func SignAuth(key ed25519.PrivateKey, nonce []byte, role string) []byte {
	return ed25519.Sign(key, authPayload(nonce, role))
}

// VerifyAuth checks a challenge answer.
func VerifyAuth(pub, nonce, sig []byte, role string) bool {
	return len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, authPayload(nonce, role), sig)
}
