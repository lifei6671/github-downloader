package network

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"
)

type RegistryCause string

const (
	registryExchange    DialStage     = "exchange"
	registryBody        DialStage     = "read_body"
	registryClose       DialStage     = "close_body"
	registryTimeout     RegistryCause = "timeout"
	registryCanceled    RegistryCause = "canceled"
	registryCertificate RegistryCause = "certificate"
	registryDNSMissing  RegistryCause = "not_found"
	RegistryDNSResolver RegistryCause = "resolver_error"
	registryNoAddress   RegistryCause = "no_usable_address"
	registryTemporary   RegistryCause = "temporary"
	RegistryReset       RegistryCause = "connection_reset"
	registryRefused     RegistryCause = "connection_refused"
	registryBrokenPipe  RegistryCause = "broken_pipe"
	registryEOF         RegistryCause = "eof"
	registryTruncated   RegistryCause = "unexpected_eof"
	registryOversize    RegistryCause = "size_limit"
	registryUnknown     RegistryCause = "other"
	registryMessage                   = "stage=%s cause=%s status=%d"
	registryDNSCounts                 = " answers=%d ipv4=%d ipv6=%d non_public=%d already_tried=%d cooling=%d"
)

// Keep only counts from the final lookup. Neither addresses nor hostnames
// belong in the registry logs. This runs only when no dial was attempted.
type dnsRejections struct {
	answers, ipv4, ipv6, nonPublic, tried, cooling int
}

func (d *dnsRejections) Error() string { return errNoUsableDNSCandidates.Error() }
func (d *dnsRejections) Unwrap() error { return errNoUsableDNSCandidates }

func rejectedDNSAnswers(ips []netip.Addr, untried func(netip.Addr) bool) *dnsRejections {
	d := &dnsRejections{answers: len(ips)}
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.Is4() {
			d.ipv4++
		} else if ip.Is6() {
			d.ipv6++
		}
		switch {
		case !publicIP(ip) && !benchmarkRange.Contains(ip):
			d.nonPublic++
		case !untried(ip):
			d.tried++
		default:
			d.cooling++
		}
	}
	return d
}

// RegistryFailure carries only fixed classifications and quota hints. In
// particular, never wrap the original error: it may contain a URL or headers.
type RegistryFailure struct {
	Stage  DialStage
	Cause  RegistryCause
	Status int
	Quota  http.Header
	dns    *dnsRejections
}

func (e *RegistryFailure) Error() string {
	message := fmt.Sprintf(registryMessage, e.Stage, e.Cause, e.Status)
	if d := e.dns; d != nil {
		message += fmt.Sprintf(registryDNSCounts, d.answers, d.ipv4, d.ipv6, d.nonPublic, d.tried, d.cooling)
	}
	return message
}

func (e *RegistryFailure) Retryable() bool {
	if e.Status != noHTTPStatus && e.Status != http.StatusOK || e.Stage == registryClose {
		return false
	}
	switch e.Cause {
	case RegistryDNSResolver, registryNoAddress:
		// Only a new lookup is allowed. The dialer still filters every answer.
		return e.Stage == DialDNS && e.Status == noHTTPStatus
	case registryTimeout, registryTemporary, RegistryReset, registryRefused, registryBrokenPipe, registryEOF, registryTruncated:
		return true
	}
	return false
}

func registryFailure(stage DialStage, err error, res *http.Response) error {
	var prior *RegistryFailure
	if errors.As(err, &prior) {
		return prior
	}
	if errors.Is(err, ErrBudget) {
		return &budgetError{RetryAt(err)}
	}
	if errors.Is(err, ErrAccountEndpoint) {
		return ErrAccountEndpoint
	}
	f := &RegistryFailure{Stage: stage, Cause: registryUnknown}
	if res != nil {
		f.Status = res.StatusCode
		f.Quota = make(http.Header)
		for _, key := range []string{headerRetryAfter, headerXRateLimitLimit, headerXRateLimitRemaining, headerXRateLimitReset, registryPollHeader} {
			if value := res.Header.Get(key); value != emptyString {
				f.Quota.Set(key, value)
			}
		}
	}
	f.classify(err)
	return f
}

func (f *RegistryFailure) classify(err error) {
	var cert *tls.CertificateVerificationError
	var dns *net.DNSError
	var n net.Error
	switch {
	case errors.As(err, &cert):
		f.Cause = registryCertificate
	case errors.Is(err, context.Canceled):
		f.Cause = registryCanceled
	case errors.Is(err, errNoUsableDNSCandidates):
		f.Stage, f.Cause = DialDNS, registryNoAddress
		errors.As(err, &f.dns)
	case errors.As(err, &dns):
		f.Stage = DialDNS
		switch {
		case dns.IsNotFound:
			f.Cause = registryDNSMissing
		case dns.Timeout():
			f.Cause = registryTimeout
		case dns.Temporary():
			f.Cause = registryTemporary
		default:
			f.Cause = RegistryDNSResolver
		}
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, socketTimeout) || errors.As(err, &n) && n.Timeout():
		f.Cause = registryTimeout
	case errors.Is(err, socketReset):
		f.Cause = RegistryReset
	case errors.Is(err, socketRefused):
		f.Cause = registryRefused
	case errors.Is(err, socketPipe):
		f.Cause = registryBrokenPipe
	case errors.Is(err, io.ErrUnexpectedEOF):
		f.Cause = registryTruncated
	case errors.Is(err, io.EOF):
		f.Cause = registryEOF
	case errors.Is(err, ErrSubscriptionPageSize):
		f.Cause = registryOversize
	}
}

// Read the whole bounded response before a retry can expose partial data.
func readRegistryBody(res *http.Response, limit int64, subscription bool) ([]byte, error) {
	data, readErr := io.ReadAll(io.LimitReader(res.Body, limit+overflowByte))
	closeErr := res.Body.Close()
	switch {
	case int64(len(data)) > limit:
		if subscription && res.StatusCode == http.StatusOK {
			return nil, ErrSubscriptionPageSize
		}
		return nil, registryFailure(registryBody, ErrSubscriptionPageSize, res)
	case readErr != nil:
		return nil, registryFailure(registryBody, readErr, res)
	case closeErr != nil:
		return nil, registryFailure(registryClose, closeErr, res)
	}
	return data, nil
}

func registryResponse(res *http.Response, limit int64, subscription bool) (*http.Response, error) {
	if res.StatusCode != http.StatusOK {
		return res, nil
	}
	data, err := readRegistryBody(res, limit, subscription)
	if err != nil {
		return nil, err
	}
	res.Body = io.NopCloser(bytes.NewReader(data))
	return res, nil
}

// RegistryPublicReader uses the anonymous service even when the workflow
// has a token. The registry poller owns retries and request accounting.
type RegistryPublicReader struct{ Service *Service }

func (r RegistryPublicReader) Do(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL == nil {
		return nil, ErrAccountEndpoint
	}
	return r.read(req, RepositoryResponseLimit(req.URL))
}

func (r RegistryPublicReader) read(req *http.Request, limit APIResponseLimit) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), accountTimeoutSeconds*time.Second)
	ctx = context.WithValue(ctx, registryValidators{}, http.Header{})
	res, err := r.Service.Do(req.WithContext(FirstHop(ctx)))
	if err != nil {
		cancel()
		return nil, registryFailure(registryExchange, err, nil)
	}
	res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
	return registryResponse(res, int64(limit), ctx.Value(subscriptionRequest{}) != nil)
}
