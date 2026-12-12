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
	closed   bool
	closeErr error
}

func (b *diagnosticBody) Close() error { b.closed = true; return b.closeErr }

func TestDiagnosticReportsCloseFailureAlongsideStatus(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	body := &diagnosticBody{Reader: strings.NewReader(emptyString), closeErr: io.ErrClosedPipe}
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: body, Request: r}, nil
	})
	check := s.CheckEndpoint(context.Background(), githubHost)
	if !body.closed || check.Status != http.StatusOK || !strings.Contains(check.Error, body.closeErr.Error()) {
		t.Fatalf(msgLostResponseOrBodyClosed, check, body.closed)
	}
}

func TestDiagnosticUsesOfficialRequestAndPreservesHTTPStatus(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	body := &diagnosticBody{Reader: strings.NewReader(emptyString)}
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodHead || r.URL.String() != urlReleaseAssetsGithubusercontentCom {
			t.Fatalf(msgUnexpectedRequest, r.Method, r.URL)
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 8*time.Second {
			t.Fatal(msgMissingEndpointBudget)
		}
		return &http.Response{StatusCode: 404, Header: make(http.Header), Body: body, Request: r}, nil
	})
	check := s.CheckEndpoint(context.Background(), releaseAssetsHost)
	if check.Error != emptyString || check.Status != 404 || check.At.IsZero() || !body.closed {
		t.Fatalf(msgLostResponseOrBodyClosed, check, body.closed)
	}
	items := s.Observations()
	if len(items) != 1 || items[0].Status != 404 || items[0].At.IsZero() {
		t.Fatalf(msgMissingActualObservation, items)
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
	if result := s.CheckEndpoint(context.Background(), testExampleCom); result.Error == emptyString || calls != 0 {
		t.Fatal(msgAcceptedUnsupportedProbeTarget)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result := s.CheckEndpoint(ctx, apiHost); result.Error == emptyString {
		t.Fatal(msgCanceledCheckSucceeded)
	}
}

func TestAPIDiagnosticUsesDocumentedGET(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		status := http.StatusNotFound
		if r.Method == http.MethodGet && r.URL.Path == rateLimitPath {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(emptyObject)), Request: r}, nil
	})
	if result := s.CheckEndpoint(context.Background(), apiHost); result.Status != 200 || result.Error != emptyString {
		t.Fatalf(msgAPIDiagnosticRejected, result)
	}
}

func TestMappingSwitchChangesCandidatesWithoutRaces(t *testing.T) {
	h := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
	s := New(h, false)
	defer s.Close()
	if len(s.candidates(githubHost)) != 1 {
		t.Fatal(msgMappingMissing)
	}
	s.SetMappingEnabled(false)
	if s.MappingEnabled() || len(s.candidates(githubHost)) != 0 {
		t.Fatal(msgMappingSwitchDidNotAffectRouting)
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
			s.candidates(githubHost)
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
			header.Set(headerRetryAfter, oneText)
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(emptyString)), Request: r}, nil
	})
	req, requestErr := http.NewRequestWithContext(context.Background(), http.MethodHead, githubBaseURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	items := s.Observations()
	if len(items) != 2 || items[0].Status != 500 || items[1].Status != 200 {
		t.Fatalf(msgMissingRetryObservations, items)
	}
	if items[1].Duration >= 500*time.Millisecond {
		t.Fatalf(msgResponseDurationIncludes1sRetryWait, items[1].Duration)
	}
}
