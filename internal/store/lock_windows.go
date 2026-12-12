//go:build windows

package store

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL(kernelDLL).NewProc(textLockFileEx)

// The operating system releases this one-byte exclusive lock on close or crash.
func lockData(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	var overlap syscall.Overlapped
	result, _, callErr := lockFileEx.Call(f.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&overlap))) // EXCLUSIVE | FAIL_IMMEDIATELY
	runtime.KeepAlive(&overlap)
	if result == 0 {
		return nil, errors.Join(callErr, f.Close())
	}
	return f, nil
}
