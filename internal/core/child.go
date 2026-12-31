package core

import (
	"bufio"
	"encoding/json"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
)

// child is a window running in its own process. Secrets reach it through
// its standard input, never the command line.
type child struct {
	mu    sync.Mutex
	in    io.WriteCloser
	lines chan string
	wakes chan string // what wakes the other machine, from a viewer
	done  chan struct{}
}

type wakeReport struct{ Wake string }

func spawn(role string, init any) (*child, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "--role="+role)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	k := &child{in: in, lines: make(chan string, 8), wakes: make(chan string, 8), done: make(chan struct{})}
	if err := json.NewEncoder(in).Encode(init); err != nil {
		cmd.Process.Kill()
	}
	go func() {
		s := bufio.NewScanner(out)
		for s.Scan() {
			var line string
			if json.Unmarshal(s.Bytes(), &line) == nil {
				k.lines <- line
				continue
			}
			var r wakeReport
			if json.Unmarshal(s.Bytes(), &r) == nil {
				k.wakes <- r.Wake
			}
		}
		close(k.lines)
		close(k.wakes)
		if err := cmd.Wait(); err != nil {
			log.Printf("%s: %v", role, err)
		}
		close(k.done)
	}()
	return k, nil
}

func (k *child) alive() bool {
	if k == nil {
		return false
	}
	select {
	case <-k.done:
		return false
	default:
		return true
	}
}

func (k *child) tell(line string) {
	if !k.alive() {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	io.WriteString(k.in, line+"\n")
}
