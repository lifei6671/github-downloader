//go:build linux || darwin

package downloader

import "golang.org/x/sys/unix"

// DiskUsage returns blocks available to a non-privileged user.
func DiskUsage(dir string) (Volume, error) {
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err != nil {
		return Volume{}, err
	}
	block := uint64(fs.Bsize)
	return Volume{Available: uint64(fs.Bavail) * block, Total: uint64(fs.Blocks) * block}, nil
}
