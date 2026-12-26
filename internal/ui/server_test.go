package ui

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func do(t *testing.T, method, url, body string, edit func(*http.Request)) (int, string) {
	t.Helper()
	r, _ := http.NewRequest(method, url, strings.NewReader(body))
	if edit != nil {
		edit(r)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestLocalServerGuards(t *testing.T) {
	l, err := NewLocal()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	JSON(l, "/api/echo", func(in struct{ A string }) (any, error) {
		if in.A == "" {
			return nil, errors.New("trống")
		}
		return in, nil
	})
	u := l.URL("api/echo")
	if c, b := do(t, "POST", u, `{"A":"x"}`, nil); c != 200 || !strings.Contains(b, `"x"`) {
		t.Fatal(c, b)
	}
	if c, b := do(t, "POST", u, `{}`, nil); c != 422 || !strings.Contains(b, "trống") {
		t.Fatal(c, b)
	}
	if c, _ := do(t, "GET", l.URL("main.html"), "", nil); c != 200 {
		t.Fatal("page:", c)
	}
	for name, f := range map[string]func(*http.Request){
		"no token":       func(r *http.Request) { r.URL.Path = "/api/echo" },
		"wrong token":    func(r *http.Request) { r.URL.Path = "/" + strings.Repeat("A", 32) + "/api/echo" },
		"rebound host":   func(r *http.Request) { r.Host = "evil.example" },
		"foreign origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
	} {
		if c, _ := do(t, "POST", u, `{"A":"x"}`, f); c != 404 {
			t.Errorf("%s: got %d", name, c)
		}
	}
}
