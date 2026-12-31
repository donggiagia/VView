package wake

import "testing"

func TestConnectionOf(t *testing.T) {
	const list = "11-22:lo\n33-44:enp1s0\n55-66:enp1s0f1\n"
	if connectionOf(list, "enp1s0") != "33-44" || connectionOf(list, "wlan0") != "" {
		t.Error("wrong connection")
	}
}
