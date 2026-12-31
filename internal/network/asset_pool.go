package network

import (
	"net/http"
	"slices"
	"time"
)

type poolKey struct {
	host  string
	route AssetRoute
}

type assetPool struct {
	candidates []string
	transport  *http.Transport
}

// A pooled direct connection is admissible only while the same route still
// authorizes the same addresses. Never capture a request or its signed URL in
// DialTLSContext. Cold DNS, synthetic answers and manual overrides with no
// comparable address snapshot use the isolated path.
func (s *Service) assetTransport(req *http.Request, path assetPath) (*http.Transport, func()) {
	host := req.URL.Hostname()
	key := poolKey{host: host, route: path.routeFor(host)}
	var addresses []string
	if key.route != SystemDNS {
		addresses = s.candidates(host)
	}
	if key.route != PreferredIP {
		ips := s.dns.cached(host)
		if len(ips) == emptyCount {
			addresses = nil
		}
		for _, ip := range ips {
			addresses = append(addresses, ip.String())
		}
	}
	if len(addresses) == emptyCount {
		transport := s.transport.Clone()
		return transport, transport.CloseIdleConnections
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.assetPools == nil {
		s.assetPools = make(map[poolKey]assetPool)
	}
	pool := s.assetPools[key]
	if !slices.Equal(pool.candidates, addresses) {
		if pool.transport != nil {
			pool.transport.CloseIdleConnections()
		}
		pool = assetPool{candidates: addresses, transport: s.transport.Clone()}
		s.assetPools[key] = pool
	}
	return pool.transport, func() {}
}

func (s *Service) resetRelayHealthLocked() {
	s.draftCooldown = nil
	for _, state := range s.relays {
		// Operator restrictions survive a network or exit change.
		state.status = RelayStatus{RelaySource: state.status.RelaySource}
		state.marketUntil = time.Time{}
		state.health = relayHealth{}
	}
	s.relayPreferred = emptyString
}
