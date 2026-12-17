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
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > testSeconds8*time.Second {
			t.Fatal(msgMissingEndpointBudget)
		}
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: body, Request: r}, nil
	})
	check := s.CheckEndpoint(context.Background(), releaseAssetsHost)
	if check.Error != emptyString || check.Status != http.StatusNotFound || check.At.IsZero() || !body.closed {
		t.Fatalf(msgLostResponseOrBodyClosed, check, body.closed)
	}
	items := s.Observations()
	if len(items) != singleItem || items[firstIndex].Status != http.StatusNotFound || items[firstIndex].At.IsZero() {
		t.Fatalf(msgMissingActualObservation, items)
	}
}

func TestDiagnosticCancellationAndHostBoundary(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if result := s.CheckEndpoint(context.Background(), testExampleCom); result.Error == emptyString || calls != wantCount0 {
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
	if result := s.CheckEndpoint(context.Background(), apiHost); result.Status != http.StatusOK || result.Error != emptyString {
		t.Fatalf(msgAPIDiagnosticRejected, result)
	}
}

func TestMappingSwitchChangesCandidatesWithoutRaces(t *testing.T) {
	h := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
	s := New(h, false)
	defer s.Close()
	if len(s.candidates(githubHost)) != singleItem {
		t.Fatal(msgMappingMissing)
	}
	s.SetMappingEnabled(false)
	if s.MappingEnabled() || len(s.candidates(githubHost)) != emptyCount {
		t.Fatal(msgMappingSwitchDidNotAffectRouting)
	}
	var wg sync.WaitGroup
	wg.Add(sampleCount2)
	go func() {
		defer wg.Done()
		for i := firstIndex; i < wantCount100; i++ {
			s.SetMappingEnabled(i%sampleCount2 == wantCount0)
		}
	}()
	go func() {
		defer wg.Done()
		for i := firstIndex; i < wantCount100; i++ {
			s.candidates(githubHost)
			s.MappingEnabled()
		}
	}()
	wg.Wait()
}

func TestObservedResponseDurationExcludesRetryWait(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		status := http.StatusOK
		header := make(http.Header)
		if calls == wantCount1 {
			status = http.StatusInternalServerError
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
	if len(items) != wantCount2 || items[firstIndex].Status != http.StatusInternalServerError || items[secondIndex].Status != http.StatusOK {
		t.Fatalf(msgMissingRetryObservations, items)
	}
	if items[secondIndex].Duration >= testMilliseconds500*time.Millisecond {
		t.Fatalf(msgResponseDurationIncludes1sRetryWait, items[secondIndex].Duration)
	}
}
