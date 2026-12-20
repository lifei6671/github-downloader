//go:build !windows

package network

import "syscall"

const (
	socketReset   = syscall.ECONNRESET
	socketRefused = syscall.ECONNREFUSED
	socketTimeout = syscall.ETIMEDOUT
	socketPipe    = syscall.EPIPE
)
