// Package ui draws VView's windows. Pages are HTML shown by WebView2 and
// served from this machine only, under an unguessable path.
package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"vview/internal/i18n"
)

//go:embed web
var files embed.FS

// Local serves pages and an API to our own windows.
type Local struct {
	token string
	host  string
	mux   *http.ServeMux
	ln    net.Listener
}

// NewLocal starts a server on a random local port. Add handlers to Mux
// paths such as "/api/state" before opening a window.
func NewLocal() (*Local, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := make([]byte, 24)
	rand.Read(b)
	l := &Local{token: base64.RawURLEncoding.EncodeToString(b), host: ln.Addr().String(), mux: http.NewServeMux(), ln: ln}
	web, err := fs.Sub(files, "web")
	if err != nil {
		return nil, err
	}
	l.mux.Handle("/", http.FileServerFS(web))
	l.Handle("/words.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(i18n.Script())
	})
	told := 0
	JSON(l, "/api/oops", func(in struct{ Text string }) (any, error) {
		if told++; told <= 20 { // a page that fails keeps failing
			log.Printf("page: %.500q", strings.ReplaceAll(in.Text, l.token, "")) // the key to this server
		}
		return nil, nil
	})
	srv := &http.Server{Handler: l, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	return l, nil
}

// Close stops the server.
func (l *Local) Close() { l.ln.Close() }

// URL is the address of a page such as "main.html".
func (l *Local) URL(page string) string { return "http://" + l.host + "/" + l.token + "/" + page }

// Handle registers a raw handler.
func (l *Local) Handle(path string, h http.HandlerFunc) { l.mux.HandleFunc(path, h) }

// ServeHTTP lets a request through only if it knows the token and comes from
// our own page. Other programs and web sites do not and cannot.
func (l *Local) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tok, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	origin := r.Header.Get("Origin")
	if subtle.ConstantTimeCompare([]byte(tok), []byte(l.token)) != 1 || r.Host != l.host ||
		(origin != "" && origin != "http://"+l.host) {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob: data:; "+
		"connect-src 'self' ws://"+l.host+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/" + rest
	r2.URL.RawPath = ""
	l.mux.ServeHTTP(w, r2)
}

// Upload registers a handler that takes a file as the body of a POST, with its
// name in the query.
func Upload(l *Local, path string, f func(ctx context.Context, name string, size int64, r io.Reader) error) {
	l.Handle(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.ContentLength < 0 {
			http.Error(w, "POST with a length only", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		var out any = struct{}{}
		if err := f(r.Context(), r.URL.Query().Get("name"), r.ContentLength, r.Body); err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			out = map[string]string{"error": err.Error()}
		}
		json.NewEncoder(w).Encode(out)
	})
}

// JSON registers a POST handler that takes In and returns a value or an
// error message for the user.
func JSON[In any](l *Local, path string, f func(In) (any, error)) {
	l.Handle(path, func(w http.ResponseWriter, r *http.Request) {
		var in In
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "Yêu cầu không hợp lệ"})
			return
		}
		out, err := f(in)
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			out = map[string]string{"error": err.Error()}
		} else if out == nil {
			out = struct{}{}
		}
		json.NewEncoder(w).Encode(out)
	})
}
