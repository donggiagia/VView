// Package pake lets two machines prove they know the same password without
// revealing it to each other or to the rendezvous server, and derives the
// keys that protect the rest of the handshake.
package pake

import (
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"

	"filippo.io/cpace"
	"golang.org/x/crypto/chacha20poly1305"
)

const label = "vview-pake-v1"

var (
	// ErrMismatch means the passwords (or the IDs) differ.
	ErrMismatch = errors.New("password mismatch")
	// ErrTampered means a sealed message was altered, replayed or reordered.
	ErrTampered = errors.New("message rejected")
)

// Keys protects messages after a successful handshake.
type Keys struct {
	send, recv   cipher.AEAD
	sendN, recvN uint64
	peerConfirm  []byte
	ownConfirm   []byte
}

// Viewer is the connecting side.
type Viewer struct {
	st   *cpace.State
	msgA []byte
}

// HostState is the answering side, waiting for proof from the viewer.
type HostState struct{ keys *Keys }

func info(viewerID, hostID string) *cpace.ContextInfo {
	return cpace.NewContextInfo(viewerID, hostID, []byte(label))
}

// Start begins a handshake.
func Start(pw, viewerID, hostID string) (*Viewer, []byte, error) {
	a, st, err := cpace.Start(pw, info(viewerID, hostID))
	return &Viewer{st, a}, a, err
}

// Respond answers a handshake. It costs the peer one password guess.
func Respond(pw, viewerID, hostID string, msgA []byte) ([]byte, *HostState, error) {
	b, k, err := cpace.Exchange(pw, info(viewerID, hostID), msgA)
	if err != nil {
		return nil, nil, err
	}
	keys, err := derive(k, msgA, b, true)
	return b, &HostState{keys}, err
}

// Finish computes the keys and the proof to send to the host.
func (v *Viewer) Finish(msgB []byte) ([]byte, *Keys, error) {
	k, err := v.st.Finish(msgB)
	if err != nil {
		return nil, nil, err
	}
	keys, err := derive(k, v.msgA, msgB, false)
	if err != nil {
		return nil, nil, err
	}
	return keys.ownConfirm, keys, nil
}

// Verify checks the viewer's proof. The host reveals its own proof only
// after that, so a wrong guess learns nothing more than "wrong".
func (h *HostState) Verify(confirm []byte) ([]byte, *Keys, error) {
	if !hmac.Equal(confirm, h.keys.peerConfirm) {
		return nil, nil, ErrMismatch
	}
	return h.keys.ownConfirm, h.keys, nil
}

// CheckHost checks the host's proof, so a fake host is detected.
func (k *Keys) CheckHost(confirm []byte) error {
	if !hmac.Equal(confirm, k.peerConfirm) {
		return ErrMismatch
	}
	return nil
}

func derive(secret, msgA, msgB []byte, host bool) (*Keys, error) {
	tr := sha256.New()
	tr.Write([]byte(label))
	for _, m := range [][]byte{msgA, msgB} {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(m)))
		tr.Write(n[:])
		tr.Write(m)
	}
	salt := tr.Sum(nil)
	get := func(name string) []byte {
		b, err := hkdf.Key(sha256.New, secret, salt, name, 32)
		if err != nil {
			panic(err) // only possible for absurd lengths
		}
		return b
	}
	v2h, err := chacha20poly1305.New(get("viewer to host"))
	if err != nil {
		return nil, err
	}
	h2v, err := chacha20poly1305.New(get("host to viewer"))
	if err != nil {
		return nil, err
	}
	cv, ch := get("viewer confirm"), get("host confirm")
	if host {
		return &Keys{send: h2v, recv: v2h, ownConfirm: ch, peerConfirm: cv}, nil
	}
	return &Keys{send: v2h, recv: h2v, ownConfirm: cv, peerConfirm: ch}, nil
}

func nonce(n uint64) []byte {
	b := make([]byte, chacha20poly1305.NonceSize)
	binary.BigEndian.PutUint64(b[4:], n)
	return b
}

// Seal encrypts the next message.
func (k *Keys) Seal(p []byte) []byte {
	out := k.send.Seal(nil, nonce(k.sendN), p, nil)
	k.sendN++
	return out
}

// Open decrypts the next message, which must arrive in order.
func (k *Keys) Open(c []byte) ([]byte, error) {
	p, err := k.recv.Open(nil, nonce(k.recvN), c, nil)
	if err != nil {
		return nil, ErrTampered
	}
	k.recvN++
	return p, nil
}
