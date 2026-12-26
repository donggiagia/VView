package files

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Folder is where received files go.
func Folder() (string, error) {
	if d := os.Getenv("VVIEW_FILES_DIR"); d != "" {
		return d, nil
	}
	d, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "VView"), nil
}

// Free is the space left for files in dir, which need not exist yet.
func Free(dir string) (int64, error) {
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var n uint64
	err = windows.GetDiskFreeSpaceEx(p, &n, nil, nil)
	return int64(min(n, 1<<62)), err
}

// markFromElsewhere makes Windows treat the file as it does a download, with
// a warning before running it. Drives without support for this are left be.
func markFromElsewhere(path string) {
	os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644)
}
