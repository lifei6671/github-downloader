//go:build linux || darwin

package downloader

import "golang.org/x/sys/unix"

func sameVolume(dir, other string) bool {
	var a, b unix.Stat_t
	return unix.Stat(dir, &a) == nil && unix.Stat(other, &b) == nil && a.Dev == b.Dev
}

// DiskUsage returns blocks available to a non-privileged user.
func DiskUsage(dir string) (Volume, error) {
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err != nil {
		return Volume{}, err
	}
	block := uint64(fs.Bsize)
	return Volume{Available: uint64(fs.Bavail) * block, Total: uint64(fs.Blocks) * block}, nil
}
