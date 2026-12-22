package catalog

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	retryFirst  = "attempt=1 elapsed_ms="
	retrySecond = "attempt=2 elapsed_ms="
	retryCause  = "stage=tcp_failed cause=connection_reset status=0"
)

type interruptedAPI struct {
	*fixtureAPI
	failures int
}

func (a *interruptedAPI) Do(r *http.Request) (*http.Response, error) {
	if a.failures > zero {
		a.failures--
		return nil, &network.RegistryFailure{Stage: network.DialTCP, Cause: network.RegistryReset}
	}
	return a.fixtureAPI.Do(r)
}

func TestPublishedTransientRecovery(t *testing.T) {
	in := CheckInput{Source: sampleID, Owner: sampleID, Commit: commitSHA, Snapshot: Digest([]byte(publishedData))}
	for _, tc := range []struct {
		failures, calls int
		success         bool
	}{
		{one, publishedReads + one, true}, {registryAttempts + one, registryAttempts, false},
	} {
		p, api := fakePoll(http.StatusOK, publishedParent, publishedRef, publishedData, publishedParent)
		var log bytes.Buffer
		p.Diagnostics, p.Authenticated = &log, true
		err := in.VerifyPublished(t.Context(), &interruptedAPI{api, tc.failures}, p)
		if (err == nil) != tc.success || p.Requests != tc.calls || !strings.Contains(log.String(), retryFirst) || !strings.Contains(log.String(), retryCause) || strings.Contains(log.String(), retrySecond) == tc.success {
			t.Fatal(err, p.Requests, log.String())
		}
		if !tc.success && !strings.Contains(err.Error(), retryCause) {
			t.Fatal(err)
		}
	}
}

func TestRegistryRetryGuards(t *testing.T) {
	for _, tc := range []struct {
		budget, status int
		header         string
		cancel         bool
		want           error
	}{
		{one, zero, empty, false, ErrLimit},
		{MaxRequests, zero, empty, true, context.Canceled},
		{MaxRequests, http.StatusOK, hdrRetry, false, nil},
		{MaxRequests, http.StatusOK, hdrRemaining, false, nil},
		{MaxRequests, http.StatusOK, hdrPoll, false, nil},
		{MaxRequests, http.StatusForbidden, empty, false, nil},
		{MaxRequests, http.StatusTooManyRequests, empty, false, nil},
		{MaxRequests, http.StatusServiceUnavailable, empty, false, nil},
	} {
		p, _ := fakePoll(http.StatusOK)
		p.Budget = tc.budget
		ctx, cancel := context.WithCancel(t.Context())
		h := make(http.Header)
		if tc.header != empty {
			h.Set(tc.header, retryDelay)
		}
		if tc.header == hdrRemaining {
			h.Set(hdrLimit, anonymousLimit)
			h.Set(hdrRemaining, anonymousLeft)
		}
		failure := &network.RegistryFailure{Stage: network.DialTCP, Cause: network.RegistryReset, Status: tc.status, Quota: h}
		_, err := p.request(ctx, http.MethodGet, func() (*http.Response, error) {
			if tc.cancel {
				cancel()
			}
			return nil, failure
		})
		cancel()
		if !errors.Is(err, failure) || tc.want != nil && !errors.Is(err, tc.want) || p.Requests != one || tc.header != empty && p.Cooldown <= p.Now().Unix() {
			t.Fatal(tc, p.Requests, p.Cooldown, err)
		}
	}
}

type interruptedDiscovery struct{ discoveryHTTP }

func (f *interruptedDiscovery) Discover(ctx context.Context, kind network.DiscoveryResource, keys []string) (*http.Response, error) {
	if f.calls == zero {
		f.calls++
		return nil, &network.RegistryFailure{Stage: network.DialTCP, Cause: network.RegistryReset}
	}
	return f.discoveryHTTP.Discover(ctx, kind, keys)
}
func TestDiscoveryRetryBudget(t *testing.T) {
	for _, tc := range []struct {
		kind          network.DiscoveryResource
		budget, calls int
		success       bool
	}{
		{network.DiscoveryRepo, MaxRequests, registryAttempts, true},
		{network.DiscoverySearch, one, one, false},
		{network.DiscoveryBatch, MaxRequests, one, false},
	} {
		p, _ := fakePoll(http.StatusOK)
		f := &interruptedDiscovery{}
		c := DiscoveryClient{Reader: f, Now: p.Now, report: &DiscoveryReport{}}
		c.poll.Budget = tc.budget
		var data upstream
		e := c.get(t.Context(), tc.kind, []string{discoveryPath}, &data)
		if (e == nil) != tc.success || f.calls != tc.calls || c.report.Requests != tc.calls || tc.kind == network.DiscoverySearch && c.report.Searches != tc.calls {
			t.Fatal(tc, f.calls, c.report, e)
		}
	}
}

type dnsSearch struct {
	discoveryHTTP
	failures int
}

func (r *dnsSearch) Discover(ctx context.Context, kind network.DiscoveryResource, keys []string) (*http.Response, error) {
	if r.calls < r.failures {
		r.calls++
		return nil, &network.RegistryFailure{Stage: network.DialDNS, Cause: network.RegistryDNSResolver}
	}
	return r.discoveryHTTP.Discover(ctx, kind, keys)
}

func TestSearchDNSRetryBudget(t *testing.T) {
	const (
		dnsDiagnostic  = "stage=dns_failed cause=resolver_error status=0"
		maxDNSAttempts = 4
		fullBackoff    = 12 * time.Second
		partialBackoff = 4 * time.Second
	)
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			failures, budget, attempts int
			success                    bool
			elapsed                    time.Duration
		}{
			{one, MaxRequests, registryAttempts, true, time.Second},
			{registryAttempts, MaxRequests, registryAttempts + one, true, partialBackoff},
			{maxDNSAttempts - one, MaxRequests, maxDNSAttempts, true, fullBackoff},
			{maxDNSAttempts, MaxRequests, maxDNSAttempts, false, fullBackoff},
			{maxDNSAttempts, registryAttempts, registryAttempts, false, time.Second},
			{one, one, one, false, zero},
		} {
			start := time.Now()
			var log bytes.Buffer
			reader := &dnsSearch{failures: tc.failures}
			client := DiscoveryClient{Reader: reader, Now: time.Now, Diagnostics: &log, report: &DiscoveryReport{}}
			client.poll.Budget = tc.budget
			var data upstream
			err := client.get(t.Context(), network.DiscoverySearch, []string{discoveryPath}, &data)
			if (err == nil) != tc.success || reader.calls != tc.attempts || client.report.Searches != tc.attempts ||
				client.report.Requests != tc.attempts || strings.Count(log.String(), dnsDiagnostic) != min(tc.failures, tc.attempts) {
				t.Fatal(tc, err, client.report, log.String())
			}
			if elapsed := time.Since(start); elapsed != tc.elapsed {
				t.Fatal(tc, elapsed)
			}
		}
	})
}

func TestDNSBackoffDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const timeout = 2 * time.Second
		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()
		p := Poller{Now: time.Now}
		f := &network.RegistryFailure{Stage: network.DialDNS, Cause: network.RegistryDNSResolver}
		_, err := p.request(ctx, http.MethodGet, func() (*http.Response, error) { return nil, f })
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, f) || p.Requests != registryAttempts {
			t.Fatal(err, p.Requests)
		}
	})
}
