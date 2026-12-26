// Command vview-server is the rendezvous server for VView.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"vview/internal/server"
)

func main() {
	addr := flag.String("listen", ":8750", "HTTP/WebSocket address")
	data := flag.String("data", "vview-ids.json", "file holding ID assignments")
	turnAddr := flag.String("turn", ":3478", "STUN/TURN address (UDP and TCP)")
	ip := flag.String("public-ip", "", "public IP of this server; required for STUN/TURN")
	private := flag.Bool("allow-private-peers", false, "let TURN relay to private addresses (LAN only)")
	cert := flag.String("tls-cert", "", "TLS certificate file (optional)")
	key := flag.String("tls-key", "", "TLS key file (optional)")
	flag.Parse()

	s, err := server.New(server.Options{DataFile: *data, TurnAddr: *turnAddr, PublicIP: *ip, AllowPrivatePeers: *private})
	if err != nil {
		log.Fatal(err)
	}
	if *ip == "" {
		log.Print("no -public-ip: STUN/TURN is off, only directly reachable machines can connect")
	}
	h := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		s.Close()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		h.Shutdown(sctx)
	}()
	log.Printf("vview-server listening on %s", *addr)
	if *cert != "" {
		err = h.ListenAndServeTLS(*cert, *key)
	} else {
		err = h.ListenAndServe()
	}
	if err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
