package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"vview/internal/i18n"
	"vview/internal/secret"
	"vview/internal/ui"
)

type version uint64 // four parts of 16 bits, as in a Windows file version

func (v version) String() string {
	return fmt.Sprintf("%d.%d.%d", v>>48, v>>32&0xffff, v>>16&0xffff)
}

// parseVersion undoes String.
func parseVersion(s string) (v version, ok bool) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) != 3 {
		return 0, false
	}
	for _, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return 0, false
		}
		v = v<<16 | version(n)
	}
	return v << 16, true
}

// askReplace offers to put this version in the place of the one running.
func askReplace(dir string, old, mine version) bool {
	speak(dir)
	yes := ui.Ask(i18n.T("VView {0} đang chạy trên máy này. Chuyển sang bản {1}?\n\nID, mật khẩu và các máy đã lưu được giữ nguyên. Kết nối đang mở sẽ bị ngắt.", old.String(), mine.String()), true)
	if yes {
		log.Printf("replacing version %v with %v", old, mine)
	}
	return yes
}

// speak picks the language for questions asked outside the main window.
func speak(dir string) {
	lang := i18n.Detect()
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err == nil {
		if st, err := secret.Open(dir); err == nil {
			if l := st.Settings().Lang; l != "" {
				lang = l
			} else if st.ID() != "" {
				lang = "vi" // what versions without a choice of language spoke
			}
		}
	}
	i18n.Set(lang)
}
