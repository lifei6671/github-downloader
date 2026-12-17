package network

import (
	"golang.org/x/sys/windows"
	"net/netip"
	"time"
)

const dnsCacheOnly = 0x10 // DNS_QUERY_NO_WIRE_QUERY

// Read remaining TTLs from the Windows DNS cache only. The system lookup
// chooses the addresses, never an additional record from the cache.
func systemExpiry(host string) map[netip.Addr]time.Time {
	out := map[netip.Addr]time.Time{}
	now := time.Now()
	for _, typ := range []uint16{windows.DNS_TYPE_A, windows.DNS_TYPE_AAAA} {
		var list *windows.DNSRecord
		if windows.DnsQuery(host, typ, dnsCacheOnly, nil, &list, nil) != nil || list == nil {
			continue
		}
		defer windows.DnsRecordListFree(list, dnsFreeRecordList)
		ttl := uint32(maxTTLSeconds)
		for r := list; r != nil; r = r.Next {
			if r.Dw&dnsSectionMask == dnsAnswerSection && (r.Type == windows.DNS_TYPE_CNAME || r.Type == typ) {
				ttl = min(ttl, r.Ttl)
			}
		}
		for r := list; r != nil; r = r.Next {
			if r.Dw&dnsSectionMask != dnsAnswerSection || r.Type != typ || int(r.Length) > len(r.Data) {
				continue
			}
			if ip, ok := netip.AddrFromSlice(r.Data[:r.Length]); ok {
				out[ip.Unmap()] = now.Add(time.Duration(ttl) * time.Second)
			}
		}
	}
	return out
}

const (
	dnsAnswerSection  = 1
	dnsFreeRecordList = 1
	dnsSectionMask    = 3
	maxTTLSeconds     = 1800
)
