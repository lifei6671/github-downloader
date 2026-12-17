package downloader

import (
	"errors"
	"fmt"
	"path/filepath"
)

// ErrDiskSpace means the transfer would consume the free-space reserve.
var ErrDiskSpace = errors.New(errMsgInsufficientDiskSpaceForDownloadAnd256MiBReserve)

const reserveBytes = 256 << 20

// Volume describes the capacity visible to the current user in bytes.
type Volume struct{ Available, Total uint64 }

func (v Volume) budget(remaining int64) (int64, error) {
	if v.Available <= reserveBytes {
		return emptyBytes, ErrDiskSpace
	}
	writable := v.Available - reserveBytes
	if remaining > emptyBytes && uint64(remaining) > writable {
		return emptyBytes, ErrDiskSpace
	}
	// Bound the interval between probes even when the server omits Content-Length.
	return int64(min(writable, freeSpaceReserveMiB<<mibShift)), nil
}

func writeBudget(path string, remaining int64) (int64, error) {
	return directoryBudget(filepath.Dir(path), remaining)
}

func directoryBudget(dir string, remaining int64) (int64, error) {
	volume, err := DiskUsage(dir)
	if errors.Is(err, errors.ErrUnsupported) {
		return freeSpaceReserveMiB << mibShift, nil
	}
	if err != nil {
		return emptyBytes, fmt.Errorf(errMsgQueryDownloadVolume, err)
	}
	return volume.budget(remaining)
}

const (
	freeSpaceReserveMiB = 16
)
