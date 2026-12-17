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
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, privateFileMode)
	if err != nil {
		return nil, err
	}
	var overlap syscall.Overlapped
	result, _, callErr := lockFileEx.Call(f.Fd(), exclusiveNoWait, reservedFlag, lockBytes, highLength, uintptr(unsafe.Pointer(&overlap))) // EXCLUSIVE | FAIL_IMMEDIATELY
	runtime.KeepAlive(&overlap)
	if result == winFailure {
		return nil, errors.Join(callErr, f.Close())
	}
	return f, nil
}

const (
	exclusiveNoWait = 3
	highLength      = 0
	lockBytes       = 1
	reservedFlag    = 0
	winFailure      = 0
)
