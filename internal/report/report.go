// Package report writes the log and puts together the one file a user sends
// in when something is wrong. Neither says who the user is or what they do:
// addresses, names of people and most of each ID are taken out.
package report

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"vview/internal/about"
)

var (
	ip4   = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`)
	ip6   = regexp.MustCompile(`(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f.]*(?:%\w+)?`)
	email = regexp.MustCompile(`[\w.%+-]+@[\w-]+(?:\.[\w-]+)+`)
	id    = regexp.MustCompile(`\b\d{3} ?\d{3} ?(\d{3})\b`)
	user  = regexp.MustCompile(`((?i:[A-Z]:\\+Users\\+)|/home/)[^\\/:"\r\n]+`)
	home  = func() string { h, _ := os.UserHomeDir(); return h }()
)

func hideIP(s string) string {
	a, err := netip.ParseAddr(s)
	switch {
	case err != nil:
		return s // a time of day, say
	case a.IsLoopback():
		return s
	case a.IsPrivate(), a.IsLinkLocalUnicast():
		return "<lan>"
	}
	return "<ip>"
}

// server finds the name of the server VView comes with, which is not shown to
// users. Network errors carry it. An IP address is dealt with as any other.
var server = named(about.DefaultServer)

func named(addr string) *regexp.Regexp {
	if _, rest, ok := strings.Cut(addr, "://"); ok {
		addr = rest
	}
	host, _, _ := strings.Cut(addr, "/")
	host, _, _ = strings.Cut(host, ":")
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return nil
	}
	return regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(host) + `\b`)
}

// Clean takes out what could tell who and where the user is, and the name of
// the server.
func Clean(s string) string {
	if server != nil {
		s = server.ReplaceAllString(s, "<server>")
	}
	if len(home) > 3 {
		s = strings.ReplaceAll(s, home, "~")
	}
	s = user.ReplaceAllString(s, "$1<user>")
	s = email.ReplaceAllString(s, "<email>")
	s = ip4.ReplaceAllStringFunc(s, hideIP)
	s = ip6.ReplaceAllStringFunc(s, hideIP)
	return id.ReplaceAllString(s, "…$1")
}

// maxLog is the size at which a new log file is begun.
const maxLog = 2 << 20

// Writer is the log file. Several processes add to it, a line at a time.
type Writer struct {
	mu sync.Mutex
	f  *os.File
}

func (w *Writer) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := io.WriteString(w.f, Clean(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// File is the file itself, for what the Go runtime writes in a crash.
func (w *Writer) File() *os.File { return w.f }

// OpenLog opens the log of a data folder.
func OpenLog(dir string) (*Writer, error) {
	os.MkdirAll(dir, 0o700)
	name := logName(dir)
	if st, err := os.Stat(name); err == nil && st.Size() > maxLog {
		os.Rename(name, name+".old")
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Writer{f: f}, nil
}

func logName(dir string) string { return filepath.Join(dir, "vview.log") }

// tail is the end of a file, from the start of a line.
func tail(name string, most int64) []byte {
	f, err := os.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	cut := st.Size() > most
	if cut {
		f.Seek(-most, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, most))
	if i := bytes.IndexByte(b, '\n'); cut && i >= 0 {
		b = b[i+1:]
	}
	return b
}

// Part is one section of the file, given as "name: value" lines.
type Part struct {
	Title string
	Lines []string
}

//go:embed intro.txt
var intro string

const mostOld, mostNew = 1 << 20, 2 << 20

// Write puts the file together: what is given, what this system is like and
// the logs found in dirs.
func Write(w io.Writer, parts []Part, dirs ...string) error {
	var b bytes.Buffer
	b.WriteString(intro)
	now := time.Now()
	parts = append([]Part{
		{"VView", []string{
			"version: " + about.Version,
			"written: " + now.Format("2006-01-02 15:04:05 -0700"),
			fmt.Sprintf("program: %s/%s, %s", runtime.GOOS, runtime.GOARCH, runtime.Version()),
		}},
		{"System", append(system(), network())},
	}, parts...)
	for _, p := range parts {
		fmt.Fprintf(&b, "\n== %s ==\n%s\n", p.Title, strings.Join(p.Lines, "\n"))
	}
	for _, d := range dirs {
		for _, l := range []struct {
			name string
			most int64
		}{{logName(d) + ".old", mostOld}, {logName(d), mostNew}} {
			if t := tail(l.name, l.most); len(t) > 0 {
				fmt.Fprintf(&b, "\n== %s ==\n%s", filepath.Join(filepath.Base(d), filepath.Base(l.name)), t)
			}
		}
	}
	_, err := io.WriteString(w, strings.ToValidUTF8(Clean(b.String()), "?"))
	return err
}

// Save writes the file into a folder under a name that tells two machines
// apart, and returns its path.
func Save(dir, id string, parts []Part, logs ...string) (string, error) {
	name := "VView-log-" + time.Now().Format("20060102-150405")
	if len(id) > 3 {
		name += "-" + id[len(id)-3:]
	}
	path := filepath.Join(dir, name+".txt")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	err = Write(f, parts, logs...)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}
