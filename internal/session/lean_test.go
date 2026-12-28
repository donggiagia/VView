package session

import (
	"net"
	"strings"
	"testing"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

type madeUp struct {
	*stdnet.Net
	list []*transport.Interface
}

func (m madeUp) Interfaces() ([]*transport.Interface, error) { return m.list, nil }

func adapter(name string, cidrs ...string) *transport.Interface {
	i := transport.NewInterface(net.Interface{Name: name, Flags: net.FlagUp})
	for _, c := range cidrs {
		ip, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		n.IP = ip
		i.AddAddress(n)
	}
	return i
}

func addresses(t *testing.T, list ...*transport.Interface) string {
	got, err := lean{madeUp{nil, list}}.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, i := range got {
		a, _ := i.Addrs()
		for _, x := range a {
			s = append(s, x.(*net.IPNet).IP.String())
		}
	}
	return strings.Join(s, " ")
}

func TestOnlyUsefulAddresses(t *testing.T) {
	lo := adapter("Loopback Pseudo-Interface 1", "127.0.0.1/8")
	if got := addresses(t, lo,
		adapter("Wi-Fi", "fe80::1/64", "192.168.1.5/24", "2405:4800::5/64"),
		adapter("vEthernet (Default Switch)", "172.20.1.1/20"),
		adapter("vEthernet (Office)", "10.0.0.5/24"), // a real network behind a switch
		adapter("Teredo Tunneling Pseudo-Interface", "2001:0:1::1/32")); got != "127.0.0.1 192.168.1.5 2405:4800::5 10.0.0.5" {
		t.Error(got)
	}
	// Two machines joined by a cable have nothing better.
	if got := addresses(t, lo, adapter("Ethernet", "169.254.7.7/16")); got != "127.0.0.1 169.254.7.7" {
		t.Error(got)
	}
}

type wrote struct {
	net.PacketConn
	n int
}

func (w *wrote) WriteTo(b []byte, _ net.Addr) (int, error) { w.n++; return len(b), nil }

func TestPrivatePeersNotAskedOfPublicRelay(t *testing.T) {
	ask := func(relay, peer string) bool {
		ip := net.ParseIP(peer)
		m, err := stun.Build(stun.TransactionID, stun.NewType(stun.MethodCreatePermission, stun.ClassRequest), as{ip})
		if err != nil {
			t.Fatal(err)
		}
		w := &wrote{}
		_, err = relayConn{w}.WriteTo(m.Raw, &net.UDPAddr{IP: net.ParseIP(relay), Port: 3478})
		return err == nil && w.n == 1
	}
	if ask("8.8.8.8", "192.168.1.5") || ask("8.8.8.8", "100.64.0.9") {
		t.Error("asked")
	}
	if !ask("8.8.8.8", "9.9.9.9") || !ask("192.168.1.2", "192.168.1.5") {
		t.Error("not asked")
	}
}

type as struct{ ip net.IP }

func (a as) AddTo(m *stun.Message) error {
	return stun.XORMappedAddress{IP: a.ip, Port: 5}.AddToAs(m, stun.AttrXORPeerAddress)
}

const sdpHead = "v=0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\n"

func cand(ip, typ string) string {
	return "a=candidate:1 1 udp 1 " + ip + " 5000 typ " + typ + "\r\n"
}

func TestAddressesInOrder(t *testing.T) {
	theirs := sdpHead + cand("192.168.1.5", "host") + cand("1.1.1.1", "srflx") + cand("2.2.2.2", "relay") + "a=end-of-candidates\r\n"
	bare, first, late := split(theirs, sdpHead+cand("3.3.3.3", "srflx"))
	if bare != sdpHead || len(first) != 2 || len(late) != 1 || !strings.Contains(late[0], "192.168.1.5") {
		t.Errorf("elsewhere: %q %q %q", bare, first, late)
	}
	for _, mine := range []string{sdpHead + cand("1.1.1.1", "srflx"), sdpHead} { // the same network, or no telling
		if _, first, late = split(theirs, mine); len(first) != 3 || len(late) != 0 {
			t.Errorf("near: %q %q", first, late)
		}
	}
}
