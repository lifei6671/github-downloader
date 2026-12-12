//go:build !windows

package network

import (
	"net/netip"
	"time"
)

// LookupNetIP alone doesn't provide a usable cache lifetime.
func systemExpiry(string) map[netip.Addr]time.Time { return nil }
