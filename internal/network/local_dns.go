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
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const aliURL = "https://dns.alidns.com/dns-query"

// No resolver recursion, proxy, cookies or requests to addresses from a
// response. Use the provider's public bootstrap, keeping the original SNI.
func aliResolver() *http.Client {
	d := net.Dialer{Timeout: 2 * time.Second}
	return &http.Client{
		Timeout:       2500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return d.DialContext(ctx, network, aliDNSEndpoint)
			},
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			MaxConnsPerHost: 1, MaxResponseHeaderBytes: 8192, DisableCompression: true,
		},
	}
}

type localCandidate struct {
	ip, source string
	until      time.Time
}

var errAnswer = errors.New(errMsgInvalidDNSResponse)

func aliQuery(ctx context.Context, client *http.Client, host string, typ dnsmessage.Type) (result []localCandidate, returnErr error) {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aliURL, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerContentType, dnsMediaType)
	req.Header.Set(headerAccept, dnsMediaType)
	started := time.Now()
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if res.StatusCode != 200 {
		return nil, &StatusError{Status: res.StatusCode, RetryAfter: res.Header.Get(headerRetryAfter)}
	}
	kind, _, err := mime.ParseMediaType(res.Header.Get(headerContentType))
	if err != nil || kind != dnsMediaType {
		return nil, errAnswer
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, 16385))
	if err != nil {
		return nil, err
	}
	var reply dnsmessage.Message
	if len(data) > 16384 || reply.Unpack(data) != nil {
		return nil, errAnswer
	}
	return answerCandidates(reply, q, started)
}

func answerCandidates(m dnsmessage.Message, q dnsmessage.Question, now time.Time) ([]localCandidate, error) {
	if !m.Response || m.Truncated || m.ID != 0 || m.OpCode != 0 || m.RCode != dnsmessage.RCodeSuccess || len(m.Questions) != 1 || m.Questions[0] != q {
		return nil, errAnswer
	}
	name := q.Name.String()
	expiry := now.Add(30 * time.Minute)
	for depth := 0; depth <= 5; depth++ {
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
				if alias != emptyString || h.TTL == 0 {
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
			if h.TTL > 0 && publicIP(ip) {
				out = append(out, localCandidate{ip.String(), textAliDNS, until})
			}
		}
		if alias == emptyString {
			return out, nil
		}
		if len(out) > 0 {
			return nil, errAnswer
		}
		name = alias
	}
	return nil, errAnswer
}

func (s *Service) lookupAli(ctx context.Context, client *http.Client, host string, typ dnsmessage.Type) ([]localCandidate, error) {
	const resolver = "dns.alidns.com"
	release, err := s.budget.acquire(ctx, resolver)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := s.budget.take(ctx, resolver, time.Now()); err != nil {
		return nil, err
	}
	out, err := aliQuery(ctx, client, host, typ)
	var status *StatusError
	if errors.As(err, &status) && (status.Status == 429 || status.Status == 503 || status.Status == 403) {
		h := http.Header{}
		h.Set(headerRetryAfter, status.RetryAfter)
		s.budget.observe(resolver, &http.Response{StatusCode: 429, Header: h}, time.Now())
	}
	return out, err
}
