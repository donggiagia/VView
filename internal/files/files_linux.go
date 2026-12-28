package files

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Folder is where the user is first offered to put a received file.
func Folder() (string, error) {
	if d := os.Getenv("VVIEW_FILES_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	conf, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if f, err := os.Open(filepath.Join(conf, "user-dirs.dirs")); err == nil {
		defer f.Close()
		for in := bufio.NewScanner(f); in.Scan(); {
			if v, ok := strings.CutPrefix(strings.TrimSpace(in.Text()), "XDG_DOWNLOAD_DIR="); ok {
				d := strings.Replace(strings.Trim(v, `"`), "$HOME", home, 1)
				if st, err := os.Stat(d); err == nil && st.IsDir() {
					return d, nil
				}
			}
		}
	}
	if d := filepath.Join(home, "Downloads"); func() bool { st, err := os.Stat(d); return err == nil && st.IsDir() }() {
		return d, nil
	}
	return home, nil
}

// Free is the space left for files in dir, which need not exist yet.
func Free(dir string) (int64, error) {
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(min(st.Bavail*uint64(st.Bsize), 1<<62)), nil
}

// markFromElsewhere gives the file the usual rights. It may not be run until
// its owner says so, which is all the marking Linux has.
func markFromElsewhere(path string) { os.Chmod(path, 0o644) }
