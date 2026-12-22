package network

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type registryDNSKey struct{}
type registryDNS struct {
	resolver    *dohResolver
	diagnostics io.Writer
}

const registryDNSLog = "registry DNS fallback provider=%s %s public_answers=%d\n"

// NewRegistryCIReader opts the official registry workflow into DNS fallback.
// The normal reader, desktop accounts and GraphQL POSTs never opt in.
func (s *Service) NewRegistryCIReader(token string, diagnostics io.Writer) *RegistryReader {
	r := s.NewRegistryReader(token)
	provider := providers[DoHCloudflare]
	r.dns = &registryDNS{&dohResolver{provider, provider.newClient()}, diagnostics}
	return r
}

func (r *RegistryReader) getContext(ctx context.Context) context.Context {
	if r.dns == nil {
		return ctx
	}
	return context.WithValue(ctx, registryDNSKey{}, r.dns)
}

func (d *registryDNS) dial(ctx context.Context, p *AccountTransport, network, address string, original error) (net.Conn, error) {
	failure, ok := original.(*RegistryFailure)
	if !ok || failure.Stage != DialDNS || failure.Status != noHTTPStatus || !failure.Retryable() || p.service.ProxyEnabled() {
		return nil, original
	}
	// Do not carry GitHub headers, request values or HTTP tracing hooks to the resolver.
	query, cancel := context.WithTimeout(context.Background(), dohTimeout)
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	defer cancel()
	defer d.resolver.client.CloseIdleConnections()
	answers, err := p.service.lookupDoH(query, d.resolver, apiHost, dnsmessage.TypeA)
	if d.diagnostics != nil {
		fmt.Fprintf(d.diagnostics, registryDNSLog, d.resolver.name, failure, len(answers))
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, original
	}
	// A resolver supplies only a public IP. The original API host, port,
	// certificate verification and single-send transport remain unchanged.
	for _, a := range answers {
		ip, err := netip.ParseAddr(a.ip)
		if err != nil || !publicIP(ip) || !time.Now().Before(a.until) || p.service.localCooling(apiHost, a.ip) {
			continue
		}
		probe := &endpointProbe{direct: true, pin: a.ip, tlsConfig: p.transport.TLSClientConfig, stage: DialTCP}
		conn, err := p.service.connectProbe(ctx, network, address, true, probe)
		if err != nil {
			return nil, registryFailure(probe.stage, err, nil)
		}
		return conn, nil
	}
	return nil, original
}
