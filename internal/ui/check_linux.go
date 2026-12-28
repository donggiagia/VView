package ui

import (
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// Check opens a small window for a moment and has a page try what VView's
// pages need. It must be called on the main thread.
func Check() ([]string, error) {
	l, err := NewLocal()
	if err != nil {
		return nil, err
	}
	defer l.Close()
	l.Handle("/ws/check", func(w http.ResponseWriter, r *http.Request) {
		if c, err := websocket.Accept(w, r, nil); err == nil {
			c.Write(r.Context(), websocket.MessageBinary, []byte("VView"))
			c.Read(r.Context())
			c.CloseNow()
		}
	})
	got := make(chan []string, 1)
	JSON(l, "/api/checked", func(in struct{ Lines []string }) (any, error) {
		select {
		case got <- in.Lines:
		default:
		}
		return nil, nil
	})
	began := time.Now()
	w, err := NewWindow(WindowOptions{Title: "VView", URL: l.URL("check.html"), W: 480, H: 320, Fixed: true})
	if err != nil {
		return nil, err
	}
	lines := []string{"FAILED: the page does not answer"}
	go func() {
		select {
		case lines = <-got:
			lines = append(lines, "opened and tested in "+time.Since(began).Round(time.Millisecond).String())
			// The calls that change the window must at least not end the program.
			for _, m := range []string{ModeMax, ModeFull, ModeNormal} {
				w.SetMode(m)
				time.Sleep(150 * time.Millisecond)
			}
			w.Show()
		case <-time.After(25 * time.Second):
		}
		w.Close()
	}()
	w.Run()
	return lines, nil
}
