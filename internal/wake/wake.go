// Package wake has a sleeping machine called by a phone that stays on in the
// same network. The machine makes a key. The phone gets it from a QR code, and
// a viewer gets it over a session it opened with the right password. With the
// key a viewer can make calls that the phone believes; the server that passes
// them on learns neither the key nor which machine they are for.
package wake

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"time"
)

const (
	keySize  = 32
	headSize = 16 // time in milliseconds, then random bytes
	callSize = headSize + sha256.Size
	// slack is how far apart the clocks of viewer and phone may be.
	slack = 15 * time.Minute
)

// ErrWireless means the machine is not on a cable, where a call seldom reaches it.
var ErrWireless = errors.New("Máy này đang dùng Wi-Fi nên có thể không gọi dậy được. Hãy cắm dây LAN")

// ErrArm means the network adapter could not be told to listen while asleep.
var ErrArm = errors.New("Không bật được Wake-on-LAN trên card mạng của máy này")

// ErrNoNetwork means there is no adapter to speak of.
var ErrNoNetwork = errors.New("Máy này chưa nối mạng")

// NewKey makes the key of a machine.
func NewKey() string {
	b := make([]byte, keySize)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Valid says whether s could be a key.
func Valid(s string) bool { _, ok := decode(s); return ok }

func decode(key string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(key)
	return b, err == nil && len(b) == keySize
}

func mac(key []byte, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// Topic is the name under which phones listen for calls made with key.
func Topic(key string) string {
	k, _ := decode(key)
	return base64.RawURLEncoding.EncodeToString(mac(k, []byte("vview-wake-topic-v1"))[:16])
}

// Call is what a phone wants to see before it wakes the machine.
func Call(key string, now time.Time) []byte {
	k, _ := decode(key)
	head := make([]byte, headSize)
	binary.BigEndian.PutUint64(head, uint64(now.UnixMilli()))
	rand.Read(head[8:])
	return append(head, mac(k, []byte("vview-wake-call-v1"), head)...)
}

// Check is the phone's side of Call; the app does the same.
func Check(key string, call []byte, now time.Time) bool {
	k, ok := decode(key)
	if !ok || len(call) != callSize || !hmac.Equal(call[headSize:], mac(k, []byte("vview-wake-call-v1"), call[:headSize])) {
		return false
	}
	return now.Sub(time.UnixMilli(int64(binary.BigEndian.Uint64(call)))).Abs() <= slack
}

// Link is the text of the QR code.
func Link(server, key string, adapter net.HardwareAddr, name string) string {
	return "vview-wake://add?" + url.Values{"v": {"1"}, "s": {server}, "k": {key}, "m": {hex.EncodeToString(adapter)}, "n": {name}}.Encode()
}

// Adapter is the network adapter this machine reaches the Internet through.
func Adapter() (*net.Interface, error) {
	c, err := net.Dial("udp4", "192.0.2.1:9") // sends nothing
	if err != nil {
		return nil, ErrNoNetwork
	}
	defer c.Close()
	mine := c.LocalAddr().(*net.UDPAddr).IP
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, i := range list {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(mine) && len(i.HardwareAddr) == 6 {
				return &i, nil
			}
		}
	}
	return nil, ErrNoNetwork
}
