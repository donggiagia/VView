package session

import (
	"errors"
	"net"
	"net/netip"
	"strings"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// lean is the network as connections should see it, without what only costs
// time: addresses no other machine can reach, and relay permissions that are
// refused after a round trip, during which nothing else is tried.
type lean struct{ transport.Net }

func newNet() (transport.Net, error) {
	if fakeNet != nil {
		return lean{fakeNet()}, nil
	}
	n, err := stdnet.NewNet()
	if err != nil {
		return nil, err
	}
	return lean{n}, nil
}

// Networks that exist only inside this machine.
var inside = []string{"vEthernet (Default Switch", "vEthernet (WSL", "vEthernet (nat", "VirtualBox Host-Only", "VMware Network Adapter VMnet", "Teredo"}

var tunnels = []netip.Prefix{netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16")} // Teredo and 6to4

func leave(name string, ip netip.Addr) bool {
	for _, p := range inside {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	for _, p := range tunnels {
		if p.Contains(ip) {
			return true
		}
	}
	return ip.IsLinkLocalUnicast()
}

// Interfaces leaves out useless addresses, unless there are no others.
func (l lean) Interfaces() ([]*transport.Interface, error) {
	all, err := l.Net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []*transport.Interface
	useful := false
	for _, i := range all {
		addrs, _ := i.Addrs()
		c := transport.NewInterface(i.Interface)
		some := false
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				return all, nil
			}
			ip, _ := netip.AddrFromSlice(n.IP)
			if ip = ip.Unmap(); leave(i.Name, ip) {
				continue
			}
			c.AddAddress(a)
			some = true
			useful = useful || !ip.IsLoopback() && i.Flags&net.FlagUp != 0
		}
		if some {
			out = append(out, c)
		}
	}
	if !useful {
		return all, nil
	}
	return out, nil
}

// ListenPacket is what the relay client calls.
func (l lean) ListenPacket(network, address string) (net.PacketConn, error) {
	c, err := l.Net.ListenPacket(network, address)
	if err != nil {
		return nil, err
	}
	return relayConn{c}, nil
}

// relayConn does not even ask a public relay to let packets through to a
// private address.
type relayConn struct{ net.PacketConn }

var errPrivate = errors.New("private address behind a public relay")

func (c relayConn) WriteTo(b []byte, to net.Addr) (int, error) {
	if len(b) > 20 && b[0] == 0 && b[1] == 8 { // CreatePermission
		if u, ok := to.(*net.UDPAddr); ok && !private(u.IP) && privatePeer(b) {
			return 0, errPrivate
		}
	}
	return c.PacketConn.WriteTo(b, to)
}

func privatePeer(b []byte) bool {
	m := &stun.Message{Raw: append([]byte(nil), b...)}
	if m.Decode() != nil {
		return false
	}
	var peer stun.XORMappedAddress
	return peer.GetFromAs(m, stun.AttrXORPeerAddress) == nil && private(peer.IP)
}
