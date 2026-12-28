// Command deb packs a Linux build of VView for Ubuntu, on any system.
//
//	deb VVIEW FOLDER    writes FOLDER/vview_<version>_amd64.deb
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"vview/internal/about"
)

const desktopFile = `[Desktop Entry]
Type=Application
Name=VView
GenericName=Remote Desktop
GenericName[vi]=Điều khiển máy tính từ xa
Comment=See and control another computer
Comment[vi]=Xem và điều khiển máy tính khác
Exec=/usr/bin/vview
Icon=vview
Terminal=false
Categories=Network;RemoteAccess;
StartupWMClass=vview
`

// What VView asks other programs and libraries for. WebKitGTK shows the
// windows and plays sound through GStreamer; parec records what is playing.
const depends = "libc6, libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0, gstreamer1.0-plugins-good, pulseaudio-utils, xdg-utils"

type file struct {
	name string // from the root, without a slash in front
	mode int64
	data []byte
}

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

// pack makes a tar.gz with the folders its files are in.
func pack(at time.Time, files ...file) []byte {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	t := tar.NewWriter(z)
	put := func(h *tar.Header, b []byte) {
		h.ModTime, h.Uname, h.Gname, h.Format = at, "root", "root", tar.FormatGNU
		if err := t.WriteHeader(h); err != nil {
			log.Fatal(err)
		}
		t.Write(b)
	}
	made := map[string]bool{}
	var folder func(string)
	folder = func(d string) {
		if made[d] {
			return
		}
		made[d] = true
		if d != "." {
			folder(path.Dir(d))
			d = "./" + d
		}
		put(&tar.Header{Typeflag: tar.TypeDir, Name: d + "/", Mode: 0o755}, nil)
	}
	for _, f := range files {
		folder(path.Dir(f.name))
		put(&tar.Header{Typeflag: tar.TypeReg, Name: "./" + f.name, Mode: f.mode, Size: int64(len(f.data))}, f.data)
	}
	t.Close()
	z.Close()
	return out.Bytes()
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("deb VVIEW FOLDER")
	}
	exe := must(os.ReadFile(os.Args[1]))
	if !bytes.HasPrefix(exe, []byte("\x7fELF")) {
		log.Fatal("not a Linux program: ", os.Args[1])
	}
	at := must(os.Stat(os.Args[1])).ModTime().Truncate(time.Second)
	files := []file{
		{"usr/bin/vview", 0o755, exe},
		{"usr/share/applications/vview.desktop", 0o644, []byte(desktopFile)},
		{"usr/share/doc/vview/copyright", 0o644, []byte(about.Copyright + "\n" + strings.Join(about.Sites[:], " | ") + "\n")},
		{"usr/share/icons/hicolor/256x256/apps/vview.png", 0o644, must(os.ReadFile("winres/icon.png"))},
		{"usr/share/icons/hicolor/48x48/apps/vview.png", 0o644, must(os.ReadFile("internal/ui/tray.png"))},
	}
	size, sums := 0, ""
	for _, f := range files {
		size += len(f.data)
		sums += fmt.Sprintf("%x  %s\n", md5.Sum(f.data), f.name)
	}
	control := fmt.Sprintf(`Package: vview
Version: %s
Architecture: amd64
Maintainer: David Le <donggiagia68@gmail.com>
Installed-Size: %d
Depends: %s
Section: net
Priority: optional
Homepage: https://%s
Description: See and control another computer
 VView shares this computer's screen, mouse and keyboard with someone who
 has its ID and password, and controls others the same way. It needs an X11
 desktop, such as that of Xubuntu.
`, about.Version, size/1024+1, depends, about.Sites[0])

	// A .deb is an ar archive with three members in this order.
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	for _, m := range []file{
		{"debian-binary", 0, []byte("2.0\n")},
		{"control.tar.gz", 0, pack(at, file{"control", 0o644, []byte(control)}, file{"md5sums", 0o644, []byte(sums)})},
		{"data.tar.gz", 0, pack(at, files...)},
	} {
		fmt.Fprintf(&deb, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, at.Unix(), 0, 0, "100644", len(m.data))
		deb.Write(m.data)
		if len(m.data)%2 == 1 {
			deb.WriteByte('\n')
		}
	}
	out := filepath.Join(os.Args[2], "vview_"+about.Version+"_amd64.deb")
	if err := os.WriteFile(out, deb.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println(out)
}
