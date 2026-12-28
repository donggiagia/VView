package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"vview/internal/about"
	"vview/internal/autostart"
	"vview/internal/core"
	"vview/internal/i18n"
	"vview/internal/secret"
	"vview/internal/service"
	"vview/internal/setup"
	"vview/internal/ui"
)

// isSetup reports whether this program is called VView-Setup-something. The
// installer is vview.exe itself under that name.
func isSetup() bool {
	exe, err := os.Executable()
	return err == nil && strings.HasPrefix(strings.ToLower(filepath.Base(exe)), "vview-setup")
}

func places(dir string) (setup.Places, error) {
	if os.Getenv("VVIEW_DATA_DIR") != "" {
		return setup.Under(dir), nil
	}
	return setup.Usual()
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

func install(dir string) {
	speak(dir)
	p, err := places(dir)
	if err != nil {
		log.Printf("setup: %v", err)
		ui.Alert("Không cài được VView vào máy này")
		return
	}
	self, _ := os.Executable()
	mine, _ := versionOf(self)
	there, _ := versionOf(p.Exe())
	if all := others(dir); len(all) > 0 {
		for _, o := range all {
			there = max(there, o.ver)
		}
		release(all)
	}
	if there > mine {
		ui.Alert(i18n.T("Máy này đã có VView {0}, mới hơn bản đang cài", there.String()))
		return
	}
	if !ui.Ask(i18n.T("Cài VView {0} vào máy này?\n\nBiểu tượng VView sẽ có ngoài desktop và trong menu Start. Nếu VView đang mở, nó sẽ được khởi động lại và kết nối đang mở sẽ bị ngắt.", about.Version), true) {
		return
	}
	if !stopOthers(dir) {
		return
	}
	if err := p.Install(); err != nil {
		log.Printf("setup: %v", err)
		ui.Alert("Không cài được VView vào máy này")
		return
	}
	log.Printf("installed %s", about.Version)
	c := exec.Command(p.Exe())
	if windows.GetCurrentProcessToken().IsElevated() {
		c = exec.Command("explorer.exe", p.Exe()) // VView itself needs no such rights
	}
	if err := c.Start(); err != nil {
		log.Printf("setup: %v", err)
	}
}

// remove is what Windows runs from its list of installed programs.
func remove(dir string) {
	speak(dir)
	p, err := places(dir)
	if err != nil || !ui.Ask(i18n.T("Gỡ VView khỏi máy này?"), false) {
		return
	}
	data := ui.Ask(i18n.T("Xóa luôn ID, mật khẩu và các máy đã lưu?\n\nChọn Không nếu sau này còn cài lại VView."), false)
	if s := service.Status(); s.Installed && os.Getenv("VVIEW_DATA_DIR") == "" {
		me, _ := service.Me()
		if o, err := service.Owner(); err == nil && o.String() == me && service.Elevated("--role=uninstall") != nil {
			ui.Alert("Không gỡ được dịch vụ")
			return
		}
	}
	if !stopOthers(dir) {
		return
	}
	core.RestoreWallpaper(dir)
	if os.Getenv("VVIEW_DATA_DIR") == "" {
		autostart.Default.Set(false)
		autostart.Default.Once(false)
	}
	if p.Remove() != nil {
		ui.Alert("Không gỡ được VView. Khởi động lại máy rồi thử lại")
		return
	}
	if data {
		for i := 0; i < 20 && os.RemoveAll(dir) != nil; i++ { // the web view lets go a little later
			time.Sleep(300 * time.Millisecond)
		}
	}
	ui.Alert("Đã gỡ VView")
}
