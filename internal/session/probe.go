package session

import (
	"time"

	"github.com/pion/webrtc/v4"

	"vview/internal/proto"
)

// Probe asks a public server how the internet sees this machine and says what
// kinds of addresses it has for others to reach.
func Probe() string {
	pc, err := newPeer([]proto.ICE{{URLs: []string{"stun:stun.cloudflare.com:3478"}}}, false)
	if err != nil {
		return "FAILED: " + err.Error()
	}
	defer discard(pc)
	if _, err := pc.CreateDataChannel("x", nil); err != nil {
		return "FAILED: " + err.Error()
	}
	began := time.Now()
	var offer webrtc.SessionDescription
	if offer, err = pc.CreateOffer(nil); err == nil {
		_, err = describe(pc, offer)
	}
	if err != nil {
		return "FAILED: " + err.Error()
	}
	return kinds(pc.LocalDescription().SDP) + " in " + ms(time.Since(began))
}
