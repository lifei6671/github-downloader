package network

import "golang.org/x/sys/windows"

const (
	socketReset   = windows.WSAECONNRESET
	socketRefused = windows.WSAECONNREFUSED
	socketTimeout = windows.WSAETIMEDOUT
	socketPipe    = windows.ERROR_BROKEN_PIPE
)
