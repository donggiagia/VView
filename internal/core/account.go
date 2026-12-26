package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"html"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"vview/internal/i18n"
	"vview/internal/proto"
	"vview/internal/relay"
)

// account is what the server knows about the person at this machine. The
// server ties their e-mail address to the device key, so there is no password
// or token to keep here.
type account struct {
	Methods []string `json:"methods"` // empty: this server has no sign-in
	Need    bool     `json:"need"`
	Email   string   `json:"email"`
	Step    string   `json:"step"` // "", "code" or "browser"
	To      string   `json:"to"`   // where the code went
	Err     string   `json:"err"`

	stop context.CancelFunc // ends the wait for the browser
}

var (
	errSignIn  = errors.New("Đăng nhập không thành công. Thử lại")
	errNoReach = errors.New("Không nối được tới máy chủ trung gian. Kiểm tra mạng và địa chỉ máy chủ")
)

func accountErr(code string) error {
	switch code {
	case "code":
		return errors.New("Mã không đúng hoặc đã hết hạn")
	case "email":
		return errors.New("Email không hợp lệ")
	case "codes":
		return errors.New("Đã gửi quá nhiều mã. Thử lại sau một giờ")
	}
	return errSignIn
}

// asViewer connects the way someone about to control a machine does, and
// notes what the server says about signing in.
func (c *core) asViewer(ctx context.Context) (*relay.Client, error) {
	server := c.store.Settings().Server
	cl, err := relay.Dial(ctx, server, c.store.Key(), proto.RoleViewer)
	if err != nil {
		return nil, errNoReach
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if server == c.store.Settings().Server {
		c.account.Methods, c.account.Need, c.account.Email = cl.Methods, cl.Need, cl.Email
	}
	return cl, nil
}

// learnAccount asks the server whether signing in is needed and done.
func (c *core) learnAccount(ctx context.Context) {
	if cl, err := c.asViewer(ctx); err == nil {
		cl.Close()
	}
}

// answer waits for the reply to m.
func answer(ctx context.Context, cl *relay.Client, m proto.Msg) (proto.Msg, error) {
	if err := cl.Send(m); err != nil {
		return proto.Msg{}, errNoReach
	}
	select {
	case r, ok := <-cl.Recv():
		switch {
		case !ok:
			return r, errNoReach
		case r.Type == proto.TError:
			return r, accountErr(r.Err)
		}
		return r, nil
	case <-ctx.Done():
		return proto.Msg{}, errSignIn
	}
}

func (c *core) signedIn(r proto.Msg) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.account.Email, c.account.Step, c.account.Err = proto.CleanEmail(r.Email), "", ""
}

// signIn starts signing in: with a code sent by mail, or in the browser.
func (c *core) signIn(how, email string) error {
	c.cancelSignIn()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	cl, err := c.asViewer(ctx)
	if err != nil {
		cancel()
		return err
	}
	done := func() { cl.Close(); cancel() }
	if !slices.Contains(cl.Methods, how) {
		done()
		return errSignIn
	}
	short, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	r, err := answer(short, cl, proto.Msg{Type: proto.TSignIn, How: how, Email: email})
	if err != nil {
		done()
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if how == "email" {
		done()
		c.account.Step, c.account.To = "code", proto.CleanEmail(r.Email)
		return nil
	}
	b, err := newBrowserSignIn(how, r.URL)
	if err != nil {
		done()
		return err
	}
	c.account.Step, c.account.stop = "browser", cancel
	go func() {
		defer done()
		err := b.run(ctx, openBrowser, func(code string) error {
			r, err := answer(ctx, cl, proto.Msg{Type: proto.TCode, How: how, Code: code, Verifier: b.verifier, Redirect: b.redirect})
			if err == nil {
				c.signedIn(r)
			}
			return err
		})
		if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
			c.mu.Lock()
			c.account.Step, c.account.Err = "", err.Error()
			c.mu.Unlock()
		}
	}()
	return nil
}

// enterCode finishes signing in with a mailed code.
func (c *core) enterCode(code string) error {
	return c.tellServer(proto.Msg{Type: proto.TCode, How: "email", Code: code})
}

func (c *core) signOut() error { return c.tellServer(proto.Msg{Type: proto.TSignOut}) }

func (c *core) tellServer(m proto.Msg) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cl, err := c.asViewer(ctx)
	if err != nil {
		return err
	}
	defer cl.Close()
	r, err := answer(ctx, cl, m)
	if err == nil {
		c.signedIn(r)
	}
	return err
}

func (c *core) cancelSignIn() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.account.stop != nil {
		c.account.stop()
	}
	c.account.stop, c.account.Step, c.account.Err = nil, "", ""
}

// Where each provider asks people to sign in. The server only fills in who is
// asking; it cannot send the browser elsewhere or ask for more than an address.
var signInPages = map[string]struct{ page, host string }{
	"google":    {"https://accounts.google.com/o/oauth2/v2/auth", "127.0.0.1"},
	"microsoft": {"https://login.microsoftonline.com/consumers/oauth2/v2.0/authorize", "localhost"},
}

// browserSignIn waits on this machine for the browser to come back from the
// provider. Only an answer to the page opened here is taken, so a link from
// someone else cannot sign them in on this machine, nor us on theirs.
type browserSignIn struct {
	verifier, state, redirect, url string

	lns []net.Listener
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newBrowserSignIn(how, from string) (*browserSignIn, error) {
	p, ok := signInPages[how]
	given, err := url.Parse(from)
	if !ok || err != nil {
		return nil, errSignIn
	}
	b := &browserSignIn{verifier: random(), state: random()}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errSignIn
	}
	b.lns = append(b.lns, ln)
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	if p.host == "localhost" { // which a browser may take for either
		if ln, err := net.Listen("tcp6", "[::1]:"+port); err == nil {
			b.lns = append(b.lns, ln)
		}
	}
	b.redirect = "http://" + p.host + ":" + port
	hash := sha256.Sum256([]byte(b.verifier))
	q := given.Query()
	b.url = p.page + "?" + url.Values{
		"client_id":             {q.Get("client_id")},
		"nonce":                 {q.Get("nonce")},
		"response_type":         {"code"},
		"scope":                 {"openid email"},
		"prompt":                {"select_account"},
		"redirect_uri":          {b.redirect},
		"state":                 {b.state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(hash[:])},
		"code_challenge_method": {"S256"},
	}.Encode()
	return b, nil
}

// run opens the page and passes on the code the browser brings back.
func (b *browserSignIn) run(ctx context.Context, open func(string) error, redeem func(code string) error) error {
	result := make(chan error, 1)
	var once sync.Once
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/" || "http://"+r.Host != b.redirect ||
			subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(b.state)) != 1 {
			http.NotFound(w, r)
			return
		}
		first := false
		once.Do(func() { first = true })
		if !first {
			http.NotFound(w, r)
			return
		}
		err := errSignIn // also when the person said no
		if code := q.Get("code"); code != "" {
			err = redeem(code)
		}
		text := i18n.T("Đã đăng nhập VView. Bạn có thể đóng trang này.")
		if err != nil {
			text = i18n.T(err.Error())
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Connection", "close")
		w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>VView</title><body style="font:20px/1.5 'Segoe UI',sans-serif;color:#10242e;margin:20vh auto;max-width:32rem;padding:0 1rem">` + html.EscapeString(text)))
		result <- err
	})}
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(end) // after the page above is delivered
	}()
	for _, ln := range b.lns {
		go srv.Serve(ln)
	}
	if err := open(b.url); err != nil {
		log.Printf("open the browser: %v", err)
		return errSignIn
	}
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return errSignIn
	}
}

func openBrowser(u string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	p, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, p, nil, nil, windows.SW_SHOWNORMAL)
}
