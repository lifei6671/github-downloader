package downloader

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// DiskUsage queries the volume containing dir, including mounted directories.
func DiskUsage(dir string) (Volume, error) {
	path, err := windows.UTF16PtrFromString(strings.TrimSuffix(filepath.Clean(dir), backslash) + backslash)
	if err != nil {
		return Volume{}, err
	}
	var v Volume
	err = windows.GetDiskFreeSpaceEx(path, &v.Available, &v.Total, nil)
	return v, err
}
