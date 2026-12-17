package network

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// DoH names are persisted. An empty name disables external resolution.
const (
	DoHAli        = "AliDNS"
	DoHCloudflare = "Cloudflare"
	DoHGoogle     = "Google"
	dohTimeout    = 5 * time.Second
)

type dohProvider struct{ name, host, endpoint string }

var providers = map[string]dohProvider{
	DoHAli:        {DoHAli, aliDNSHost, aliDNSEndpoint},
	DoHCloudflare: {DoHCloudflare, cloudflareDNSHost, cloudflareDNSEndpoint},
	DoHGoogle:     {DoHGoogle, googleDNSHost, googleDNSEndpoint},
}

// DoHSelection uses the stable provider order below in saved preferences.
type DoHSelection [dohProviderCount]bool

func DoHProviders() [dohProviderCount]string { return [...]string{DoHAli, DoHCloudflare, DoHGoogle} }

type dohResolver struct {
	dohProvider
	client *http.Client
}

// No resolver recursion, proxy, cookies or requests to addresses from a
// response. Use the provider's public bootstrap, keeping the original SNI.
func (p dohProvider) newClient() *http.Client {
	d := net.Dialer{Timeout: dohTimeout}
	return &http.Client{
		Timeout:       dohTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return d.DialContext(ctx, network, p.endpoint)
			},
			TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2: true, MaxConnsPerHost: dohHostConnections, MaxResponseHeaderBytes: dohHeaderLimit, DisableCompression: true,
		},
	}
}

type dohResult struct {
	lookup  DoHLookup
	answers []localCandidate
}

// Give each question its own deadline, including waiting for a request slot.
// Store results in provider and family order, independent of arrival order.
func (s *Service) queryFamilies(ctx context.Context, host string, doh []*dohResolver, ipv6 bool) []dohResult {
	types := []dnsmessage.Type{dnsmessage.TypeA}
	if ipv6 {
		types = append(types, dnsmessage.TypeAAAA)
	}
	results := make([]dohResult, len(doh)*len(types))
	var wg sync.WaitGroup
	for i, d := range doh {
		for j, typ := range types {
			wg.Go(func() {
				start := time.Now()
				query, cancel := context.WithTimeout(ctx, dohTimeout)
				defer cancel()
				answers, err := s.lookupDoH(query, d, host, typ)
				q := DoHLookup{Provider: d.name, Family: FamilyIPv4, Duration: time.Since(start), Answers: len(answers)}
				if typ == dnsmessage.TypeAAAA {
					q.Family = FamilyIPv6
				}
				var status *StatusError
				switch {
				case errors.As(err, &status):
					q.Status, q.Reason = status.Status, localHTTPReason(status.Status)
				case errors.Is(err, ErrBudget):
					q.Reason = reasonCooldown
				case errors.Is(err, errAnswer):
					q.Reason = reasonDNSFailed
				case err != nil:
					q.Reason = localFailure(err)
				}
				if err != nil {
					answers = nil
					q.Answers = emptyCount
				}
				results[i*len(types)+j] = dohResult{q, answers}
			})
		}
	}
	wg.Wait()
	return results
}

type localCandidate struct {
	ip, source string
	until      time.Time
}

var errAnswer = errors.New(errMsgInvalidDNSResponse)

func (d *dohResolver) query(ctx context.Context, host string, typ dnsmessage.Type) (result []localCandidate, returnErr error) {
	qname, err := dnsmessage.NewName(host + dot)
	if err != nil {
		return nil, err
	}
	q := dnsmessage.Question{Name: qname, Type: typ, Class: dnsmessage.ClassINET}
	msg := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	data, err := msg.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpsPrefix+d.host+dohPath, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerContentType, dnsMediaType)
	req.Header.Set(headerAccept, dnsMediaType)
	started := time.Now()
	res, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if res.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: res.StatusCode, RetryAfter: res.Header.Get(headerRetryAfter)}
	}
	kind, _, err := mime.ParseMediaType(res.Header.Get(headerContentType))
	if err != nil || kind != dnsMediaType {
		return nil, errAnswer
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, dohReadLimit))
	if err != nil {
		return nil, err
	}
	var reply dnsmessage.Message
	if len(data) > dohBodyLimit || reply.Unpack(data) != nil {
		return nil, errAnswer
	}
	return answerCandidates(reply, q, started, d.name)
}

func answerCandidates(m dnsmessage.Message, q dnsmessage.Question, now time.Time, source string) ([]localCandidate, error) {
	if !m.Response || m.Truncated || m.ID != unsetID || m.OpCode != dnsQueryOpcode || m.RCode != dnsmessage.RCodeSuccess || len(m.Questions) != singleItem || m.Questions[firstIndex] != q {
		return nil, errAnswer
	}
	name := q.Name.String()
	expiry := now.Add(dnsCacheMinutes * time.Minute)
	for depth := initialDepth; depth <= maxCNAMEDepth; depth++ {
		var out []localCandidate
		alias := emptyString
		for _, rr := range m.Answers {
			h := rr.Header
			if h.Class != dnsmessage.ClassINET || !strings.EqualFold(name, h.Name.String()) {
				continue
			}
			until := now.Add(time.Duration(h.TTL) * time.Second)
			if until.After(expiry) {
				until = expiry
			}
			var ip netip.Addr
			switch a := rr.Body.(type) {
			case *dnsmessage.CNAMEResource:
				if alias != emptyString || h.TTL == expiredTTL {
					return nil, errAnswer
				}
				alias = a.CNAME.String()
				expiry = until
				continue
			case *dnsmessage.AResource:
				if q.Type != dnsmessage.TypeA {
					continue
				}
				ip = netip.AddrFrom4(a.A)
			case *dnsmessage.AAAAResource:
				if q.Type != dnsmessage.TypeAAAA {
					continue
				}
				ip = netip.AddrFrom16(a.AAAA).Unmap()
			default:
				continue
			}
			if h.TTL > expiredTTL && publicIP(ip) {
				out = append(out, localCandidate{ip.String(), source, until})
			}
		}
		if alias == emptyString {
			return out, nil
		}
		if len(out) > emptyCount {
			return nil, errAnswer
		}
		name = alias
	}
	return nil, errAnswer
}

func (s *Service) lookupDoH(ctx context.Context, d *dohResolver, host string, typ dnsmessage.Type) ([]localCandidate, error) {
	// Both selection workers share this limit. Queue before taking a global
	// slot so slow resolvers leave room for queries and downloads.
	select {
	case s.budget.doh <- struct{}{}:
		defer func() { <-s.budget.doh }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	resolver := d.host
	release, err := s.budget.acquire(ctx, resolver)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.budget.take(ctx, resolver, time.Now()); err != nil {
		return nil, err
	}
	out, err := d.query(ctx, host, typ)
	var status *StatusError
	if errors.As(err, &status) && (status.Status == http.StatusTooManyRequests || status.Status == http.StatusServiceUnavailable || status.Status == http.StatusForbidden) {
		h := http.Header{}
		h.Set(headerRetryAfter, status.RetryAfter)
		s.budget.observe(resolver, &http.Response{StatusCode: http.StatusTooManyRequests, Header: h}, time.Now())
	}
	return out, err
}

const (
	aliDNSHost            = "dns.alidns.com"
	cloudflareDNSEndpoint = "1.1.1.1:443"
	cloudflareDNSHost     = "cloudflare-dns.com"
	dnsCacheMinutes       = 30
	dnsQueryOpcode        = 0
	dohBodyLimit          = 16384
	dohHeaderLimit        = 8192
	dohHostConnections    = 2
	dohPath               = "/dns-query"
	dohProviderCount      = 3
	dohReadLimit          = 16385
	expiredTTL            = 0
	googleDNSEndpoint     = "8.8.8.8:443"
	googleDNSHost         = "dns.google"
	initialDepth          = 0
	maxCNAMEDepth         = 5
)
