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

const htmlAttachmentBody = "<html><body>legitimate release document</body></html>"

type retryClient struct {
	*http.Client
	relayData string
	relayID   string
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
	if !p.OfficialOnly && p.Order[firstIndex] == network.ThirdParty {
		data, source = testOops, network.RelayID
		if c.relayData != emptyString {
			data = c.relayData
		}
	}
	length := int64(len(data))
	if source == network.RelayID && c.relayID != emptyString {
		source = c.relayID
	}
	if network.IsRelay(source) && c.chunked {
		length = -unitStep
	}
	return &http.Response{Request: req, StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data)), ContentLength: length}, source, nil
}

func TestRejectedRelayLengthDiscardedOnOfficialRetry(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		size           int64
		chunked        bool
		wantHash       string
	}{
		{testWrongContentLength, sourceOfficialAPI, sampleCount4, false, emptyString},
		{testOversizedStream, sourceOfficialAPI, sampleCount4, true, emptyString},
		{testInferredLengthAndWrongDigest, sourceOfficialWeb, -unitStep, false, digest(testErrorPage)},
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
			failed := e.Tasks()[firstIndex]
			if failed.State != StateFailed || failed.Source != network.RelayID || failed.FinalSHA256 != tc.wantHash || failed.Generation != sampleRevision1 {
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
			got := reopened.Tasks()[firstIndex]
			if got.Generation != sampleRevision2 || !got.Verified() || got.Resource.Size != sampleBytes4 || got.Source != sourceOfficial || client.calls != wantCount2 || !client.policy.OfficialOnly || client.policy.Order != client.AssetOrder() {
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
	}{{sourceOfficialAPI, sampleCount10}, {sourceOfficialWeb, -unitStep}} {
		task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: sampleBytes10, DigestSource: tc.provider}, path)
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
	client := &retryClient{Client: s.Client(), err: &network.StatusError{Status: http.StatusInternalServerError}}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: -unitStep}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); !errors.Is(err, client.err) || client.calls != wantCount1 {
		t.Fatalf(msgCallsErr, client.calls, err)
	}
}

func TestDigestMismatchRetryStartsFreshOnOfficial(t *testing.T) {
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client()}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: sampleBytes4, SHA256: digest(testGood), DigestSource: sourceOfficialAPI}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); err == nil || e.Tasks()[firstIndex].FinalSHA256 != digest(testOops) {
		t.Fatal(msgExpectedRejectedRelayData, err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.Tasks()[firstIndex]; got.Generation != sampleRevision2 || !got.Verified() || got.Source != sourceOfficial || client.calls != wantCount2 || !client.policy.OfficialOnly || client.policy.Order != client.AssetOrder() {
		t.Fatal(got, client.calls, client.policy)
	}
}

type sourceClient struct {
	*http.Client
	source, expected string
}

func TestRemovedCustomRelayRecovery(t *testing.T) {
	const customAddress = "https://mirror.example.org/gh/"
	ep, err := network.ParseRelayEndpoint(customAddress, network.RelayURL)
	if err != nil {
		t.Fatal(err)
	}
	custom := (network.RelayChoice{}).Edit(testGood, ep, true)
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client(), relayID: custom.ID, relayData: testErrorPage}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: sampleBytes4, SHA256: digest(testGood), DigestSource: sourceOfficialAPI}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); err == nil || !e.Tasks()[firstIndex].OfficialOnly || e.Tasks()[firstIndex].Source != custom.ID {
		t.Fatal(msgAcceptedInvalidRelayData)
	}
	client.relayID = emptyString
	reopened, err := New(t.Context(), e.db, client)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Shutdown()
	if err = reopened.RunQueued(t.Context(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := reopened.Tasks()[firstIndex]; got.Generation != sampleRevision2 || got.Source != sourceOfficial || !client.policy.OfficialOnly || !got.Verified() {
		t.Fatal(got)
	}
}

func TestManualRetryKeepsFileSizeRefusalAcrossReopen(t *testing.T) {
	const refusedEndpoint = "https://mirror.example.org/gh/url?"
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client(), relayData: testGood}
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: sampleBytes4, SHA256: digest(testGood), DigestSource: sourceOfficialAPI}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = StateFailed
	task.RelayRound = network.RelayRound{TooLarge: refusedEndpoint, Attempts: wantCount2}
	if err := e.db.SaveTask(t.Context(), task.ID, task); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(t.Context(), e.db, client)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Shutdown()
	if err := reopened.RunQueued(t.Context(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if round := client.policy.Round; round == nil || *round != (network.RelayRound{TooLarge: refusedEndpoint}) {
		t.Fatal(round)
	}
}

func TestNonOfficialDigestStaysOfficialOnly(t *testing.T) {
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client()}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: sampleBytes4, SHA256: digest(testGood)}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.RunQueued(t.Context(), task.ID, nil); err != nil || !client.policy.OfficialOnly || e.Tasks()[firstIndex].Source != sourceOfficial {
		t.Fatal(msgAcceptedInvalidRelayData, err)
	}
}

func TestRetainPrefixUntilExplicitRestart(t *testing.T) {
	e, s, path := fixture(t, nil)
	client := &retryClient{Client: s.Client(), err: network.ErrNoRange, relayData: testGood}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: sampleBytes4, SHA256: digest(testGood)}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = StatePaused
	task.Committed = sampleBytes2
	task.PrefixSHA256 = digest(testGood[:sampleCount2])
	if err := os.WriteFile(task.TempPath, []byte(testGood[:sampleCount2]), privateFileMode); err != nil {
		t.Fatal(err)
	}
	if err := e.save(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	for range sampleCount2 {
		seen := map[TransferStep]bool{}
		err := e.RunQueued(t.Context(), task.ID, func(t Task) { seen[t.Step] = true })
		saved := e.Tasks()[firstIndex]
		if !errors.Is(err, network.ErrNoRange) || !seen[CheckingPrefix] || !seen[Resuming] || saved.Generation != sampleRevision1 || saved.Committed != sampleBytes2 || saved.Step != wantCount0 || saved.State != StateFailed {
			t.Fatal(saved, seen, err)
		}
		if b, err := os.ReadFile(task.TempPath); err != nil || string(b) != testGood[:sampleCount2] {
			t.Fatal(b, err)
		}
	}
	client.err = nil
	if err := e.PrepareRestartQueued(t.Context(), task.ID, nil)(); err != nil {
		t.Fatal(err)
	}
	if got := e.Tasks()[firstIndex]; got.Generation != sampleRevision2 || got.State != StateCompleted || got.FinalSHA256 != digest(testGood) {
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
			data := strings.Repeat(testAbcdef, sampleSize40000)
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
				start := firstIndex
				body := data
				if r.Header.Get(headerRange) != emptyString {
					if _, err := fmt.Sscanf(r.Header.Get(headerRange), rangeFormat, &start); err != nil {
						t.Error(err)
						return
					}
					w.Header().Set(headerContentRange, fmt.Sprintf(contentRangeFormat, start, len(data)-lastIndexOffset, len(data)))
					w.WriteHeader(http.StatusPartialContent)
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
				if task.Committed > sampleBytes0 {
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
			completed := e.Tasks()[firstIndex]
			if completed.Source != testGhProxy || completed.FinalSHA256 != client.expected || completed.State != StateCompleted {
				t.Fatalf(msgWrongProvenanceOrDigest, completed)
			}
		})
	}
}

func TestHTMLAttachmentUsesDigestInsteadOfMIMEGuess(t *testing.T) {
	for _, body := range []string{htmlAttachmentBody, fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess} {
		t.Run(fmt.Sprint(body == htmlAttachmentBody), func(t *testing.T) {
			e, server, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(headerContentType, htmlMediaType)
				if _, err := fmt.Fprint(w, body); err != nil {
					t.Error(err)
				}
			})
			e.http = &sourceClient{Client: server.Client(), source: testGhProxy, expected: digest(htmlAttachmentBody)}
			task, err := e.Enqueue(context.Background(), Resource{URL: server.URL, Size: -unitStep, SHA256: digest(htmlAttachmentBody)}, path)
			if err != nil {
				t.Fatal(err)
			}
			err = e.Run(context.Background(), task.ID, nil)
			if body == htmlAttachmentBody {
				if err != nil || e.Tasks()[firstIndex].State != StateCompleted {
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
	if c.calls > wantCount0 {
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
	status := http.StatusOK
	source := testGhProxy
	header := make(http.Header)
	var body io.ReadCloser
	if c.calls == wantCount1 {
		if p.AfterBodyFailure || p.FailedSource != emptyString {
			c.t.Fatal(msgNewTaskInheritedAStreamFailure)
		}
		body = io.NopCloser(io.MultiReader(strings.NewReader(testAbc), readError{}))
	} else {
		if !p.AfterBodyFailure || p.FailedSource != testGhProxy || req.Header.Get(headerRange) != testBytes3 {
			c.t.Fatal(msgFailedEndpointOrCheckpointNotPropagated, p, req.Header)
		}
		status = http.StatusPartialContent
		source = testGhproxyNet
		header.Set(headerContentRange, testBytes356)
		body = io.NopCloser(strings.NewReader(testDef))
	}
	length := int64(sampleCount6)
	if status == http.StatusPartialContent {
		length = sampleCount3
	}
	return &http.Response{StatusCode: status, Header: header, Body: body, ContentLength: length, Request: req}, source, nil
}

type readError struct{}

func (readError) Read([]byte) (int, error) { return sampleCount0, io.ErrUnexpectedEOF }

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
	return &http.Response{Request: req, StatusCode: http.StatusOK, ContentLength: sampleBytes6, Body: io.NopCloser(body)}, sourceOfficial, nil
}

func TestRestartWithoutValidatorKeepsFailedSource(t *testing.T) {
	e, server, path := fixture(t, nil)
	client := &interruptedOfficial{Client: server.Client()}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: server.URL, Size: sampleBytes6}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RunQueued(t.Context(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	got := e.Tasks()[firstIndex]
	if client.calls != wantCount2 || got.Generation != sampleRevision2 || got.State != StateCompleted || got.FinalSHA256 != digest(testAbcdef) {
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
	task, err := e.Enqueue(context.Background(), Resource{URL: urlGithubComABReleasesDownloadV1A, Size: sampleBytes6, SHA256: digest(testAbcdef)}, filepath.Join(dir, testA2))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	task = e.Tasks()[firstIndex]
	if task.PrefixSource != mixedPrefixSource || task.Source != testGhproxyNet || task.FinalSHA256 != digest(testAbcdef) || client.calls != wantCount2 {
		t.Fatal(task, client.calls)
	}
}

const (
	sampleRevision1 = 1
)

type recoveredPrefixClient struct {
	*retryClient
	rejected string
	origin   network.RelayOrigin
}

func (c *recoveredPrefixClient) RejectRelayPrefix(id string, origin network.RelayOrigin) {
	c.rejected, c.origin = id, origin
}

const (
	recoveredExtension = "reviewed-recovered"
	recoveredDomain    = "recovered.example.org"
)

func TestCompleteRecoveredRelayCheckpointRejectsSingleOriginOnly(t *testing.T) {
	alias := network.StoredRelayID(recoveredExtension)
	origin := network.RelayOrigin{ID: recoveredExtension, Revision: sampleRevision1, Sequence: sampleRevision2, Endpoint: network.RelayEndpoint{Host: recoveredDomain, Format: network.RelayURL}}
	for _, tc := range []struct {
		prefix, body, expected, rejected string
	}{
		{alias, testOops, testGood, alias},
		{mixedPrefixSource, testOops, testGood, emptyString},
		{emptyString, testOops, testGood, emptyString},
		{alias, fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess, testGood, emptyString},
		{alias, fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess, fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess, emptyString},
	} {
		e, server, path := fixture(t, nil)
		client := &recoveredPrefixClient{retryClient: &retryClient{Client: server.Client()}}
		task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: int64(len(tc.body)), SHA256: digest(tc.expected), DigestSource: sourceOfficialAPI}, path)
		if err != nil {
			t.Fatal(err)
		}
		task.State, task.Committed, task.PrefixSHA256 = StateDownloading, task.Resource.Size, digest(tc.body)
		task.PrefixSource, task.Source, task.PrefixOrigin = tc.prefix, alias, origin
		if err = os.WriteFile(task.TempPath, []byte(tc.body), privateFileMode); err != nil {
			t.Fatal(err)
		}
		if err = e.save(t.Context(), task); err != nil {
			t.Fatal(err)
		}
		reopened, err := New(t.Context(), e.db, client)
		if err != nil {
			t.Fatal(err)
		}
		err = reopened.RunQueued(t.Context(), task.ID, nil)
		got := reopened.Tasks()[firstIndex]
		reopened.Shutdown()
		failed := tc.expected != tc.body
		if (err != nil) != failed || got.OfficialOnly != failed || client.calls != emptyCount || client.rejected != tc.rejected || client.rejected != emptyString && client.origin != origin {
			t.Fatal(tc, err, got, client.rejected, client.origin)
		}
	}
}

func TestShortChunkedErrorPageRecoveryBeforeTerminalSave(t *testing.T) {
	e, server, path := fixture(t, nil)
	client := &retryClient{Client: server.Client(), relayData: fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess, chunked: true}
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: int64(len(htmlAttachmentBody)), SHA256: digest(htmlAttachmentBody), DigestSource: sourceOfficialAPI}, path)
	if err != nil {
		t.Fatal(err)
	}
	// Stop at the transfer boundary, before run can persist the terminal state.
	policy := network.AssetPolicy{Order: client.AssetOrder(), SHA256: task.Resource.SHA256}
	if err := e.transfer(t.Context(), &task, nil, noRestarts, policy, client); err == nil || !task.OfficialOnly {
		t.Fatal(err, task)
	}
	reopened, err := New(t.Context(), e.db, client)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Shutdown()
	recovered := reopened.Tasks()[firstIndex]
	if !recovered.OfficialOnly || recovered.State != StatePaused {
		t.Fatal(recovered.State, recovered.Committed, recovered.OfficialOnly)
	}
	client.err = io.ErrClosedPipe
	if err := reopened.RunQueued(t.Context(), task.ID, nil); !errors.Is(err, client.err) ||
		!client.policy.OfficialOnly || client.policy.Offset != emptyBytes || reopened.Tasks()[firstIndex].Generation != task.Generation+singleItem {
		t.Fatal(err, client.policy)
	}
}

func TestShortChunkedErrorPageCannotBecomeResumePrefix(t *testing.T) {
	e, server, path := fixture(t, nil)
	client := &retryClient{Client: server.Client(), relayData: fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess, chunked: true}
	e.http = client
	task, err := e.Enqueue(t.Context(), Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: int64(len(htmlAttachmentBody)), SHA256: digest(htmlAttachmentBody), DigestSource: sourceOfficialAPI}, path)
	if err != nil {
		t.Fatal(err)
	}
	err = e.RunQueued(t.Context(), task.ID, nil)
	got := e.Tasks()[firstIndex]
	if err == nil || got.State != StateFailed || !got.OfficialOnly || client.calls != wantCount1 {
		t.Fatal(err, got, client.calls)
	}
}
