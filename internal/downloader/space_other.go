//go:build !windows && !linux && !darwin

package downloader

import "errors"

func sameVolume(dir, other string) bool { return dir == other }

// DiskUsage is unavailable outside the supported desktop targets.
func DiskUsage(string) (Volume, error) { return Volume{}, errors.ErrUnsupported }
