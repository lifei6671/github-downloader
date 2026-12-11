package network

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type diagnosticTransport func(*http.Request) (*http.Response, error)

func (f diagnosticTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type diagnosticBody struct {
	io.Reader
	closed bool
}

func (b *diagnosticBody) Close() error { b.closed = true; return nil }

func TestDiagnosticUsesOfficialRequestAndPreservesHTTPStatus(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	body := &diagnosticBody{Reader: strings.NewReader("")}
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodHead || r.URL.String() != "https://release-assets.githubusercontent.com/" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 8*time.Second {
			t.Fatal("missing endpoint budget")
		}
		return &http.Response{StatusCode: 404, Header: make(http.Header), Body: body, Request: r}, nil
	})
	check := s.CheckEndpoint(context.Background(), "release-assets.githubusercontent.com")
	if check.Error != "" || check.Status != 404 || check.At.IsZero() || !body.closed {
		t.Fatalf("lost response or body: %+v, closed=%v", check, body.closed)
	}
	items := s.Observations()
	if len(items) != 1 || items[0].Status != 404 || items[0].At.IsZero() {
		t.Fatalf("missing actual observation: %+v", items)
	}
}

func TestDiagnosticCancellationAndHostBoundary(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := 0
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if result := s.CheckEndpoint(context.Background(), "example.com"); result.Error == "" || calls != 0 {
		t.Fatal("accepted unsupported probe target")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result := s.CheckEndpoint(ctx, "api.github.com"); result.Error == "" {
		t.Fatal("canceled check succeeded")
	}
}

func TestAPIDiagnosticUsesDocumentedGET(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		status := http.StatusNotFound
		if r.Method == http.MethodGet && r.URL.Path == "/rate_limit" {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
	})
	if result := s.CheckEndpoint(context.Background(), "api.github.com"); result.Status != 200 || result.Error != "" {
		t.Fatalf("API diagnostic rejected: %+v", result)
	}
}

func TestMappingSwitchChangesCandidatesWithoutRaces(t *testing.T) {
	h := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{"github.com": {"8.8.8.8"}}}}
	s := New(h, false)
	defer s.Close()
	if len(s.candidates("github.com")) != 1 {
		t.Fatal("mapping missing")
	}
	s.SetMappingEnabled(false)
	if s.MappingEnabled() || len(s.candidates("github.com")) != 0 {
		t.Fatal("mapping switch did not affect routing")
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			s.SetMappingEnabled(i%2 == 0)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			s.candidates("github.com")
			s.MappingEnabled()
		}
	}()
	wg.Wait()
}

func TestObservedResponseDurationExcludesRetryWait(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := 0
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		status := 200
		header := make(http.Header)
		if calls == 1 {
			status = 500
			header.Set("Retry-After", "1")
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodHead, "https://github.com/", nil)
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	items := s.Observations()
	if len(items) != 2 || items[0].Status != 500 || items[1].Status != 200 {
		t.Fatalf("missing retry observations: %+v", items)
	}
	if items[1].Duration >= 500*time.Millisecond {
		t.Fatalf("response duration includes 1s retry wait: %v", items[1].Duration)
	}
}
