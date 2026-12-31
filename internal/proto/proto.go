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
	// The second answer names the server, which cannot use it elsewhere.
	authContext2 = "vview-auth-v2"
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
	TSignIn    = "signin"
	TCode      = "code"
	TSigned    = "signed"
	TSignOut   = "signout"

	// Waking a machine that sleeps: see internal/wake.
	TWatch   = "watch"   // phone → server, first of all: tell me of calls for Topics
	TWake    = "wake"    // viewer → server → phone: Data calls the machine of Topic
	TRinging = "ringing" // server → viewer: a phone has been told
	TWoke    = "woke"    // phone → server → viewer: it has called, unless Err says otherwise
)

// Error codes carried in Msg.Err.
const (
	ErrOffline = "offline"
	ErrRate    = "rate"
	ErrAuth    = "auth"
	ErrBad     = "bad"
	ErrSignIn  = "signin"
	ErrNoPhone = "nophone" // no phone listens for calls to this machine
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

	// Signing in, on servers that have it.
	Sig2     []byte   `json:"sig2,omitempty"`
	How      string   `json:"how,omitempty"` // google, microsoft or email
	Methods  []string `json:"methods,omitempty"`
	Need     bool     `json:"need,omitempty"`
	Email    string   `json:"email,omitempty"`
	URL      string   `json:"url,omitempty"`
	Code     string   `json:"code,omitempty"`
	Verifier string   `json:"verifier,omitempty"`
	Redirect string   `json:"redirect,omitempty"`

	Topic  string `json:"topic,omitempty"`
	Topics string `json:"topics,omitempty"` // separated by spaces
}

// MaxTopics is how many machines one phone may look after.
const MaxTopics = 64

// ParseTopics takes a phone's list apart, or returns nil if it is not one.
func ParseTopics(s string) []string {
	list := strings.Fields(s)
	if len(list) == 0 || len(list) > MaxTopics {
		return nil
	}
	for _, t := range list {
		if !ValidTopic(t) {
			return nil
		}
	}
	return list
}

// ValidTopic says whether s looks like what wake.Topic returns.
func ValidTopic(s string) bool {
	return len(s) == 22 && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

// CleanEmail returns an address fit to show, or "". It comes from the server
// and ends up on screen as a name to trust.
func CleanEmail(s string) string {
	if len(s) > 254 || strings.Count(s, "@") != 1 {
		return ""
	}
	for _, r := range s {
		if r <= ' ' || r > '~' || strings.ContainsRune(`<>()"\,;:`, r) {
			return ""
		}
	}
	return s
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

// SignAuthFor is SignAuth for one server only.
func SignAuthFor(key ed25519.PrivateKey, nonce []byte, role, server string) []byte {
	return ed25519.Sign(key, append([]byte(authContext2+"|"+role+"|"+server+"|"), nonce...))
}

// VerifyAuth checks a challenge answer.
func VerifyAuth(pub, nonce, sig []byte, role string) bool {
	return len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, authPayload(nonce, role), sig)
}
