package downloader

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func sameVolume(dir, other string) bool {
	root := func(name string) string {
		path, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return emptyString
		}
		buf := make([]uint16, len(name)+windows.MAX_PATH)
		if windows.GetVolumePathName(path, &buf[firstIndex], uint32(len(buf))) != nil {
			return filepath.VolumeName(name)
		}
		return strings.TrimSuffix(windows.UTF16ToString(buf), backslash)
	}
	return strings.EqualFold(root(dir), root(other))
}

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
