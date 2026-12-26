package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func fixture(t *testing.T, handler http.HandlerFunc) (*Engine, *httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	e, err := New(context.Background(), db, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		e.Shutdown()
		server.Close()
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return e, server, filepath.Join(dir, testAssetBin)
}

func digest(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

type failedCloseBody struct {
	*strings.Reader
	err error
}

func (b failedCloseBody) Close() error { return b.err }

type failedCloseClient struct{ err error }

func (c failedCloseClient) Do(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode:    http.StatusOK,
		ContentLength: sampleBytes4,
		Body:          failedCloseBody{strings.NewReader(testData), c.err},
	}, nil
}

func TestPersistedTaskReason(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{Name: samplePrivateTest, Server: sample192021}, ReasonDNS},
		{&os.PathError{Op: sampleWrite, Path: samplePrivate, Err: os.ErrPermission}, ReasonFile},
		{errors.New(urlExampleTestTokenPrivate), ReasonUnknown},
		{ErrDiskSpace, ErrDiskSpace.Error()},
		{network.ErrNoRange, network.ErrNoRange.Error()},
		{errors.Join(network.ErrProxyTargetTLS, network.TLSHostname), string(network.TLSHostname)},
		{&network.StatusError{Status: http.StatusTooManyRequests, RetryAfter: samplePrivate}, sampleHTTP429},
		{errors.New(errMsgSHA256Mismatch), errMsgSHA256Mismatch},
	} {
		if got := taskReason(tc.err); got != tc.want {
			t.Errorf(msgGotQWantQ, got, tc.want)
		}
	}
}

func TestResponseCloseFailureStopsPublication(t *testing.T) {
	e, server, path := fixture(t, nil)
	closeErr := errors.New(testResponseCloseFailed)
	e.http = failedCloseClient{closeErr}
	ctx := context.Background()
	task, err := e.Enqueue(ctx, Resource{URL: server.URL, Size: sampleBytes4, SHA256: digest(testData)}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(ctx, task.ID, nil); !errors.Is(err, closeErr) {
		t.Fatalf(msgExpectedResponseCloseErrorGot, err)
	}
	if task := e.Tasks()[firstIndex]; task.Error != ReasonUnknown {
		t.Fatal(msgPersistedRawResponseError, task.Error)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(msgUnexpectedPublicationAfterCloseFailure, err)
	}
}

func TestDownloadAndNoOverwrite(t *testing.T) {
	data := strings.Repeat(testAsset, sampleSize10000)
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerETag, quotedV1)
		if _, err := fmt.Fprint(w, data); err != nil {
			t.Error(err)
		}
	})
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: int64(len(data)), SHA256: digest(data)}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != data || e.Tasks()[firstIndex].State != StateCompleted {
		t.Fatal(msgFileOrCompletionMismatch)
	}
	if _, err = e.Enqueue(context.Background(), Resource{URL: s.URL, Size: unknownSize}, path); err == nil {
		t.Fatal(msgExistingFileAccepted)
	}
}

func TestResumeVerifiesPrefixAndTruncatesTail(t *testing.T) {
	data := testAbcdefghij
	var ranged atomic.Bool
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerRange) != testBytes4 || r.Header.Get(headerIfRange) != quotedV1 {
			t.Errorf(msgBadResumeHeaders, r.Header)
		}
		ranged.Store(true)
		w.Header().Set(headerETag, quotedV1)
		w.Header().Set(headerContentRange, testBytes4910)
		w.WriteHeader(http.StatusPartialContent)
		if _, err := fmt.Fprint(w, data[fifthIndex:]); err != nil {
			t.Error(err)
		}
	})
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: sampleBytes10, SHA256: digest(data)}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.Committed = sampleBytes4
	task.PrefixSHA256 = digest(data[:sampleCount4])
	task.Validator = quotedV1
	task.State = StatePaused
	if err = os.WriteFile(task.TempPath, []byte(data[:sampleCount4]+testUncommittedGarbage), privateFileMode); err != nil {
		t.Fatal(err)
	}
	if err = e.save(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != data || !ranged.Load() {
		t.Fatal(msgPrefixTailRecoveryFailed)
	}
}

func TestResumeRejectsChangedETagWithoutDigest(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusPartialContent} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(headerETag, sampleChanged)
				data := testAbcdefghij
				if r.Header.Get(headerRange) != emptyString && status == http.StatusPartialContent {
					w.Header().Set(headerContentRange, testBytes4910)
					w.WriteHeader(status)
					data = data[fifthIndex:]
				}
				if _, err := fmt.Fprint(w, data); err != nil {
					t.Error(err)
				}
			})
			task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: sampleBytes10}, path)
			if err != nil {
				t.Fatal(err)
			}
			task.Committed = sampleBytes4
			task.PrefixSHA256 = digest(testOops)
			task.Validator = quotedV1
			task.State = StatePaused
			if err := os.WriteFile(task.TempPath, []byte(testOops), privateFileMode); err != nil {
				t.Fatal(err)
			}
			if err := e.save(t.Context(), task); err != nil {
				t.Fatal(err)
			}
			if err := e.RunQueued(t.Context(), task.ID, nil); err != nil {
				t.Fatal(err)
			}
			if got := e.Tasks()[firstIndex]; got.Generation != sampleRevision2 || got.FinalSHA256 != digest(testAbcdefghij) {
				t.Fatal(got)
			}
		})
	}
}

func TestInvalidRangeAndDigestNeverPublish(t *testing.T) {
	for _, mode := range []string{testRange, testDigest} {
		t.Run(mode, func(t *testing.T) {
			e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if mode == testRange {
					w.Header().Set(headerContentRange, testBytes134)
					w.WriteHeader(http.StatusPartialContent)
				}
				if _, err := fmt.Fprint(w, testData); err != nil {
					t.Error(err)
				}
			})
			task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: sampleBytes4, SHA256: digest(testElse)}, path)
			if err != nil {
				t.Fatal(err)
			}
			if err = e.Run(context.Background(), task.ID, nil); err == nil {
				t.Fatal(msgInvalidTransferSucceeded)
			}
			if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(msgInvalidTransferPublished)
			}
		})
	}
}

func TestCancellationCommitsSafePrefixAndStops(t *testing.T) {
	started := make(chan struct{})
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerETag, quotedV1)
		if _, err := fmt.Fprint(w, strings.Repeat(testX, sampleSize4096)); err != nil {
			t.Error(err)
		}
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: unknownSize}, path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, signalBuffer)
	go func() { done <- e.Run(context.Background(), task.ID, nil) }()
	<-started
	if err = e.Stop(task.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf(msgCancellationCommitsSafePrefixAndStops, err)
		}
	case <-time.After(testSeconds3 * time.Second):
		t.Fatal(msgWorkerDidNotStop)
	}
	current := e.Tasks()[firstIndex]
	if current.State != StatePaused {
		t.Fatalf(msgCancellationCommitsSafePrefixAndStops2, current)
	}
	if current.Committed > sampleBytes0 {
		prefix, readErr := os.ReadFile(current.TempPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if digest(string(prefix[:current.Committed])) != current.PrefixSHA256 {
			t.Fatal(msgUnsafeCheckpoint)
		}
	}
}

func TestPendingPublicationRecoversExistingFile(t *testing.T) {
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { t.Fatal(msgRecoveryShouldNotAccessNetwork) })
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: sampleBytes4}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = StateFinalizing
	task.Committed = sampleBytes4
	task.FinalSHA256 = digest(testData)
	if err := os.WriteFile(path, []byte(testData), privateFileMode); err != nil {
		t.Fatal(err)
	}
	if err = e.save(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if e.Tasks()[firstIndex].State != StateCompleted {
		t.Fatal(e.Tasks())
	}
}

func TestPendingPublicationRejectsChangedTemporaryFile(t *testing.T) {
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error(msgRecoveryShouldNotRequestNetwork) })
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: sampleBytes4}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = StateFinalizing
	task.Committed = sampleBytes4
	task.FinalSHA256 = digest(testData)
	if err = os.WriteFile(task.TempPath, []byte(testEvil), privateFileMode); err != nil {
		t.Fatal(err)
	}
	if err = e.save(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err == nil {
		t.Fatal(msgChangedTemporaryFilePublished)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(msgUnexpectedFinalFile)
	}
}

const (
	msgGotQWantQ                 = "got %q want %q"
	msgPersistedRawResponseError = "persisted raw response error"
	sample192021                 = "192.0.2.1"
	sampleChanged                = `"changed"`
	sampleHTTP429                = "HTTP 429"
	samplePrivate                = "private"
	samplePrivateTest            = "private.test"
	sampleRevision2              = 2
	sampleWrite                  = "write"
	urlExampleTestTokenPrivate   = "https://example.test?token=private"
)
