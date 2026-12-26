package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBrowserSignIn(t *testing.T) {
	for how, host := range map[string]string{"google": "127.0.0.1", "microsoft": "localhost"} {
		t.Run(how, func(t *testing.T) {
			// A server that is up to no good: another site and wider access.
			b, err := newBrowserSignIn(how, "https://evil.example/x?client_id=c1&nonce=n1&scope=everything&redirect_uri=https://evil.example")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			get := func(u string) (int, string) {
				r, err := http.Get(u)
				if err != nil {
					t.Error(err)
					return 0, ""
				}
				defer r.Body.Close()
				body, _ := io.ReadAll(r.Body)
				return r.StatusCode, string(body)
			}
			redeemed := ""
			err = b.run(ctx, func(at string) error {
				u, _ := url.Parse(at)
				q := u.Query()
				if u.Scheme+"://"+u.Host+u.Path != signInPages[how].page || q.Get("scope") != "openid email" ||
					q.Get("client_id") != "c1" || q.Get("nonce") != "n1" {
					t.Errorf("opened %s", at)
				}
				sum := sha256.Sum256([]byte(b.verifier))
				if q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
					t.Error("wrong challenge")
				}
				back := q.Get("redirect_uri")
				if !strings.HasPrefix(back, "http://"+host+":") {
					t.Errorf("comes back to %s", back)
				}
				go func() {
					for _, bad := range []string{"/?code=evil", "/?code=evil&state=guess", "/x?code=evil&state=" + q.Get("state")} {
						if s, _ := get(back + bad); s != http.StatusNotFound {
							t.Errorf("%s: %d", bad, s)
						}
					}
					if s, page := get(back + "/?code=good&state=" + q.Get("state")); s != 200 || !strings.Contains(page, "Đã đăng nhập") {
						t.Errorf("%d %s", s, page)
					}
				}()
				return nil
			}, func(code string) error { redeemed += code; return nil })
			if err != nil || redeemed != "good" {
				t.Errorf("%q, %v", redeemed, err)
			}
			time.Sleep(50 * time.Millisecond)
			if _, err := http.Get(b.redirect); err == nil {
				t.Error("still listening")
			}
		})
	}
}

func TestBrowserSignInRefused(t *testing.T) {
	b, err := newBrowserSignIn("google", "https://x/?client_id=c")
	if err != nil {
		t.Fatal(err)
	}
	err = b.run(context.Background(), func(string) error {
		go http.Get(b.redirect + "/?error=access_denied&state=" + b.state)
		return nil
	}, func(string) error { t.Error("redeemed"); return nil })
	if !errors.Is(err, errSignIn) {
		t.Error(err)
	}
	if _, err := newBrowserSignIn("other", ""); err == nil {
		t.Error("unknown provider accepted")
	}
}
