package report

import (
	"fmt"
	"log"
	"net"
	"runtime"
	"strings"
	"time"
)

// network says what kinds of networks this machine is on. The names are those
// of the adapters, which give away VPNs.
func network() string {
	list, err := net.Interfaces()
	if err != nil {
		return "network: " + err.Error()
	}
	var out []string
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		kinds := map[string]bool{}
		var said []string
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			k := "IPv4"
			if n.IP.To4() == nil {
				k = "IPv6"
			}
			switch {
			case n.IP.IsLinkLocalUnicast():
				continue // every adapter has one
			case n.IP.IsPrivate():
				k = "private " + k
			default:
				k = "public " + k
			}
			if !kinds[k] {
				kinds[k] = true
				said = append(said, k)
			}
		}
		if len(said) > 0 {
			out = append(out, fmt.Sprintf("%s (%s, MTU %d)", i.Name, strings.Join(said, ", "), i.MTU))
		}
	}
	if len(out) == 0 {
		return "network: none"
	}
	return "network: " + strings.Join(out, "; ")
}

// addresses changes whenever this machine's addresses do.
func addresses() string {
	list, _ := net.InterfaceAddrs()
	var b strings.Builder
	for _, a := range list {
		b.WriteString(a.String() + " ")
	}
	return b.String()
}

const lookEvery = 15 * time.Second

// Watch notes in the log what happens to the machine that breaks connections:
// sleep, and changes of network. It does not return.
func Watch() {
	was, seen := addresses(), time.Now().Round(0) // Round: go by the clock on the wall
	for n := 1; ; n++ {
		time.Sleep(lookEvery)
		now := time.Now().Round(0)
		if d := now.Sub(seen); d > 3*lookEvery || d < -lookEvery {
			log.Printf("this machine was asleep, busy or had its clock set: %v went by instead of %v", d.Round(time.Second), lookEvery)
		}
		seen = now
		if a := addresses(); a != was {
			was = a
			log.Print("the network has changed: " + strings.TrimPrefix(network(), "network: "))
		}
		if n%(int(time.Hour/lookEvery)) == 0 {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			log.Printf("still here: %d MB in use, %d tasks", m.Sys>>20, runtime.NumGoroutine())
		}
	}
}
