package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type retryClient struct {
	*http.Client
	relayData string
	chunked   bool
	calls     int
	err       error
	policy    network.AssetPolicy
}

func (*retryClient) AssetOrder() network.AssetOrder {
	return network.AssetOrder{network.ThirdParty, network.SystemDNS, network.PreferredIP}
}

func (c *retryClient) DoAsset(req *http.Request, p network.AssetPolicy) (*http.Response, string, error) {
	c.calls++
	c.policy = p
	if c.err != nil {
		return nil, sourceOfficial, c.err
	}
	data, source := testGood, sourceOfficial
	if !p.OfficialOnly && p.Order[0] == network.ThirdParty {
		data, source = testOops, network.RelayID
		if c.relayData != emptyString {
			data = c.relayData
		}
	}
	length := int64(len(data))
	if source == network.RelayID && c.chunked {
		length = -1
	}
	return &http.Response{Request: req, StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), ContentLength: length}, source, nil
}

func TestRejectedRelayLengthDiscardedOnOfficialRetry(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		size           int64
		chunked        bool
		wantHash       string
	}{
		{testWrongContentLength, sourceOfficialAPI, 4, false, emptyString},
		{testOversizedStream, sourceOfficialAPI, 4, true, emptyString},
		{testInferredLengthAndWrongDigest, sourceOfficialWeb, -1, false, digest(testErrorPage)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, s, path := fixture(t, nil)
			client := &retryClient{Client: s.Client(), relayData: testErrorPage, chunked: tc.chunked}
			e.http = client
			task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: tc.size, SHA256: digest(testGood), DigestSource: tc.provider}, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.RunQueued(t.Context(), task.ID, nil); err == nil {
				t.Fatal(msgAcceptedInvalidRelayData)
			}
			failed := e.Tasks()[0]
			if failed.State != StateFailed || failed.Source != network.RelayID || failed.FinalSHA256 != tc.wantHash || failed.Generation != 1 {
				t.Fatalf(msgLostRejectedSourceOrPrematurelyResetTask, failed)
			}
			reopened, err := New(t.Context(), e.db, client)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Shutdown()
			if err := reopened.RunQueued(t.Context(), task.ID, nil); err != nil {
				t.Fatal(err)
			}
			got := reopened.Tasks()[0]
			if got.Generation != 2 || !got.Verified() || got.Resource.Size != 4 || got.Source != sourceOfficial || client.calls != 2 || !client.policy.OfficialOnly || client.policy.Order != client.AssetOrder() {
				t.Fatal(got, client.policy)
			}
		})
	}
}

func TestResetPreservesAPILengthAndDiscardsLegacyRelayLength(t *testing.T) {
	e, s, path := fixture(t, nil)
	for _, tc := range []struct {
		provider string
		want     int64
	}{{sourceOfficialAPI, 10}, {sourceOfficialWeb, -1}} {
		task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: 10, DigestSource: tc.provider}, path)
		if err != nil {
			t.Fatal(err)
		}
		task.Source = network.RelayID
		if err := e.reset(t.Context(), &task); err != nil || task.Resource.Size != tc.want {
			t.Fatalf(msgSizeErr, tc.provider, task.Resource.Size, err)
		}
	}
}

func TestAssetOpenDoesNotReplayExhaustedRoutes(t *testing.T) {
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client(), err: &network.StatusError{Status: 500}}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: -1}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); !errors.Is(err, client.err) || client.calls != 1 {
		t.Fatalf(msgCallsErr, client.calls, err)
	}
}

func TestDigestMismatchRetryStartsFreshOnOfficial(t *testing.T) {
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client()}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: 4, SHA256: digest(testGood), DigestSource: sourceOfficialAPI}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); err == nil || e.Tasks()[0].FinalSHA256 != digest(testOops) {
		t.Fatal(msgExpectedRejectedRelayData, err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.Tasks()[0]; got.Generation != 2 || !got.Verified() || got.Source != sourceOfficial || client.calls != 2 || !client.policy.OfficialOnly || client.policy.Order != client.AssetOrder() {
		t.Fatal(got, client.calls, client.policy)
	}
}

type sourceClient struct {
	*http.Client
	source, expected string
}

func TestRetainPrefixUntilExplicitRestart(t *testing.T) {
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client(), err: network.ErrNoRange, relayData: testGood}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: 4, SHA256: digest(testGood)}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = StatePaused
	task.Committed = 2
	task.PrefixSHA256 = digest(testGood[:2])
	if err := os.WriteFile(task.TempPath, []byte(testGood[:2]), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.save(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		seen := map[TransferStep]bool{}
		err := e.RunQueued(t.Context(), task.ID, func(t Task) { seen[t.Step] = true })
		saved := e.Tasks()[0]
		if !errors.Is(err, network.ErrNoRange) || !seen[CheckingPrefix] || !seen[Resuming] || saved.Generation != 1 || saved.Committed != 2 || saved.Step != 0 || saved.State != StateFailed {
			t.Fatal(saved, seen, err)
		}
		if b, err := os.ReadFile(task.TempPath); err != nil || string(b) != testGood[:2] {
			t.Fatal(b, err)
		}
	}
	client.err = nil
	if err := e.PrepareRestartQueued(t.Context(), task.ID, nil)(); err != nil {
		t.Fatal(err)
	}
	if got := e.Tasks()[0]; got.Generation != 2 || got.State != StateCompleted || got.FinalSHA256 != digest(testGood) {
		t.Fatal(got)
	}
}

func (c *sourceClient) DoAsset(req *http.Request, policy network.AssetPolicy) (*http.Response, string, error) {
	if policy.SHA256 != c.expected {
		return nil, c.source, errors.New(testTrustedDigestWasNotPassedToTransport)
	}
	res, err := c.Do(req)
	return res, c.source, err
}

func TestSourceSwitchResumeStillRequiresFullDigest(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprint(corrupt), func(t *testing.T) {
			data := strings.Repeat(testAbcdef, 40000)
			dir := t.TempDir()
			db, err := store.Open(filepath.Join(dir, databaseFilename))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			}()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start := 0
				body := data
				if r.Header.Get(headerRange) != emptyString {
					if _, err := fmt.Sscanf(r.Header.Get(headerRange), rangeFormat, &start); err != nil {
						t.Error(err)
						return
					}
					w.Header().Set(headerContentRange, fmt.Sprintf(contentRangeFormat, start, len(data)-1, len(data)))
					w.WriteHeader(206)
					if corrupt {
						body = strings.Repeat(testX2, len(data))
					}
				}
				if _, err := fmt.Fprint(w, body[start:]); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			client := &sourceClient{Client: server.Client(), source: sourceOfficial, expected: digest(data)}
			e, err := New(context.Background(), db, client)
			if err != nil {
				t.Fatal(err)
			}
			defer e.Shutdown()
			path := filepath.Join(dir, testAssetBin)
			task, err := e.Enqueue(context.Background(), Resource{URL: server.URL, Size: int64(len(data)), SHA256: client.expected}, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			err = e.Run(ctx, task.ID, func(task Task) {
				if task.Committed > 0 {
					cancel()
				}
			})
			cancel()
			if !errors.Is(err, context.Canceled) {
				t.Fatalf(msgPause, err)
			}
			client.source = testGhProxy
			err = e.Run(context.Background(), task.ID, nil)
			if corrupt {
				if err == nil {
					t.Fatal(msgCorruptRelayPublished)
				}
				if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
					t.Fatal(msgUnverifiedOutputExists)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			completed := e.Tasks()[0]
			if completed.Source != testGhProxy || completed.FinalSHA256 != client.expected || completed.State != StateCompleted {
				t.Fatalf(msgWrongProvenanceOrDigest, completed)
			}
		})
	}
}

func TestHTMLAttachmentUsesDigestInsteadOfMIMEGuess(t *testing.T) {
	const expected = "<html><body>legitimate release document</body></html>"
	for _, body := range []string{expected, fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess} {
		t.Run(fmt.Sprint(body == expected), func(t *testing.T) {
			e, server, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(headerContentType, htmlMediaType)
				if _, err := fmt.Fprint(w, body); err != nil {
					t.Error(err)
				}
			})
			e.http = &sourceClient{Client: server.Client(), source: testGhProxy, expected: digest(expected)}
			task, err := e.Enqueue(context.Background(), Resource{URL: server.URL, Size: -1, SHA256: digest(expected)}, path)
			if err != nil {
				t.Fatal(err)
			}
			err = e.Run(context.Background(), task.ID, nil)
			if body == expected {
				if err != nil || e.Tasks()[0].State != StateCompleted {
					t.Fatalf(msgLegitimateHTMLRejected, err)
				}
				return
			}
			if err == nil {
				t.Fatal(msgHTMLErrorPageBecameACompletedAsset)
			}
			if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
				t.Fatal(msgHTMLErrorPagePublished)
			}
		})
	}
}

// A truncated relay stream must identify that endpoint when the engine resumes.
type failedRelayClient struct {
	t     *testing.T
	calls int
}

func (c *failedRelayClient) AssetOrder() network.AssetOrder {
	if c.calls > 0 {
		return network.DefaultAssetOrder()
	}
	return network.AssetOrder{network.ThirdParty, network.SystemDNS, network.PreferredIP}
}

func (c *failedRelayClient) Do(*http.Request) (*http.Response, error) {
	return nil, errors.New(testUnexpectedPlainRequest)
}
func (c *failedRelayClient) DoAsset(req *http.Request, p network.AssetPolicy) (*http.Response, string, error) {
	c.calls++
	if p.Order != (network.AssetOrder{network.ThirdParty, network.SystemDNS, network.PreferredIP}) {
		c.t.Fatal(msgRouteChangesMustNotReorderARunningTask, p.Order)
	}
	status := 200
	source := testGhProxy
	header := make(http.Header)
	var body io.ReadCloser
	if c.calls == 1 {
		if p.AfterBodyFailure || p.FailedSource != emptyString {
			c.t.Fatal(msgNewTaskInheritedAStreamFailure)
		}
		body = io.NopCloser(io.MultiReader(strings.NewReader(testAbc), readError{}))
	} else {
		if !p.AfterBodyFailure || p.FailedSource != testGhProxy || req.Header.Get(headerRange) != testBytes3 {
			c.t.Fatal(msgFailedEndpointOrCheckpointNotPropagated, p, req.Header)
		}
		status = 206
		source = testGhproxyNet
		header.Set(headerContentRange, testBytes356)
		body = io.NopCloser(strings.NewReader(testDef))
	}
	length := int64(6)
	if status == 206 {
		length = 3
	}
	return &http.Response{StatusCode: status, Header: header, Body: body, ContentLength: length, Request: req}, source, nil
}

type readError struct{}

func (readError) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

type interruptedOfficial struct {
	*http.Client
	calls int
}

func (c *interruptedOfficial) DoAsset(req *http.Request, p network.AssetPolicy) (*http.Response, string, error) {
	c.calls++
	if req.Header.Get(headerRange) != emptyString || req.Header.Get(headerIfRange) != emptyString {
		return nil, emptyString, errors.New(testUnsafePartialRequestWithoutAValidator)
	}
	var body io.Reader = strings.NewReader(testAbcdef)
	if !p.AfterBodyFailure || p.FailedSource != sourceOfficial {
		body = io.MultiReader(strings.NewReader(testBad), readError{})
	}
	return &http.Response{Request: req, StatusCode: 200, ContentLength: 6, Body: io.NopCloser(body)}, sourceOfficial, nil
}

func TestRestartWithoutValidatorKeepsFailedSource(t *testing.T) {
	e, server, path := fixture(t, nil)
	client := &interruptedOfficial{Client: server.Client()}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: server.URL, Size: 6}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RunQueued(t.Context(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	got := e.Tasks()[0]
	if client.calls != 2 || got.Generation != 2 || got.State != StateCompleted || got.FinalSHA256 != digest(testAbcdef) {
		t.Fatalf(msgRequestsTask, client.calls, got)
	}
}

func TestBodyFailureCarriesSourceAndSafeOffsetToNextEndpoint(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	client := &failedRelayClient{t: t}
	e, err := New(context.Background(), db, client)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Shutdown()
	task, err := e.Enqueue(context.Background(), Resource{URL: urlGithubComABReleasesDownloadV1A, Size: 6, SHA256: digest(testAbcdef)}, filepath.Join(dir, testA2))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	task = e.Tasks()[0]
	if task.Source != testGhproxyNet || task.FinalSHA256 != digest(testAbcdef) || client.calls != 2 {
		t.Fatal(task, client.calls)
	}
}
