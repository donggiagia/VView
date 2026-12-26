package relay

import "testing"

func TestServerURL(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4":            "ws://1.2.3.4:8750/ws",
		" 1.2.3.4:9000 ":     "ws://1.2.3.4:9000/ws",
		"https://a.vn":       "wss://a.vn/ws",
		"a.b.workers.dev":    "wss://a.b.workers.dev/ws",
		"a.b.workers.dev/":   "wss://a.b.workers.dev/ws",
		"a.vn:8750":          "ws://a.vn:8750/ws",
		"MAY-CHU":            "ws://MAY-CHU:8750/ws",
		"wss://a.vn:444/x?y": "wss://a.vn:444/ws",
	} {
		if got, err := ServerURL(in); err != nil || got != want {
			t.Errorf("%q → %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ftp://a", "ws://"} {
		if _, err := ServerURL(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}
