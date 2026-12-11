package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

func fixture(t *testing.T, handler http.HandlerFunc) (*Engine, *httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	e, err := New(context.Background(), db, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Shutdown(); server.Close(); db.Close() })
	return e, server, filepath.Join(dir, "asset.bin")
}

func digest(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func TestDownloadAndNoOverwrite(t *testing.T) {
	data := strings.Repeat("asset", 10000)
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set("ETag", `"v1"`); fmt.Fprint(w, data) })
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: int64(len(data)), SHA256: digest(data)}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != data || e.Tasks()[0].State != "Completed" {
		t.Fatal("file or completion mismatch")
	}
	if _, err = e.Enqueue(context.Background(), Resource{URL: s.URL, Size: -1}, path); err == nil {
		t.Fatal("existing file accepted")
	}
}

func TestResumeVerifiesPrefixAndTruncatesTail(t *testing.T) {
	data := "abcdefghij"
	var ranged atomic.Bool
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=4-" || r.Header.Get("If-Range") != `"v1"` {
			t.Errorf("bad resume headers: %v", r.Header)
		}
		ranged.Store(true)
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Range", "bytes 4-9/10")
		w.WriteHeader(206)
		fmt.Fprint(w, data[4:])
	})
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: 10, SHA256: digest(data)}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.Committed = 4
	task.PrefixSHA256 = digest(data[:4])
	task.Validator = `"v1"`
	task.State = "Paused"
	if err = os.WriteFile(task.TempPath, []byte(data[:4]+"uncommitted garbage"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = e.save(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != data || !ranged.Load() {
		t.Fatal("prefix/tail recovery failed")
	}
}

func TestInvalidRangeAndDigestNeverPublish(t *testing.T) {
	for _, mode := range []string{"range", "digest"} {
		t.Run(mode, func(t *testing.T) {
			e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if mode == "range" {
					w.Header().Set("Content-Range", "bytes 1-3/4")
					w.WriteHeader(206)
				}
				fmt.Fprint(w, "data")
			})
			task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: 4, SHA256: digest("else")}, path)
			if err != nil {
				t.Fatal(err)
			}
			if err = e.Run(context.Background(), task.ID, nil); err == nil {
				t.Fatal("invalid transfer succeeded")
			}
			if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("invalid transfer published")
			}
		})
	}
}

func TestCancellationCommitsSafePrefixAndStops(t *testing.T) {
	started := make(chan struct{})
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, strings.Repeat("x", 4096))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: -1}, path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.Run(context.Background(), task.ID, nil) }()
	<-started
	if err = e.Stop(task.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop")
	}
	current := e.Tasks()[0]
	if current.State != "Paused" {
		t.Fatalf("%+v", current)
	}
	if current.Committed > 0 {
		prefix, _ := os.ReadFile(current.TempPath)
		if digest(string(prefix[:current.Committed])) != current.PrefixSHA256 {
			t.Fatal("unsafe checkpoint")
		}
	}
}

func TestPendingPublicationRecoversExistingFile(t *testing.T) {
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { t.Fatal("recovery should not access network") })
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: 4}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = "Finalizing"
	task.Committed = 4
	task.FinalSHA256 = digest("data")
	os.WriteFile(path, []byte("data"), 0600)
	if err = e.save(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if e.Tasks()[0].State != "Completed" {
		t.Fatal(e.Tasks())
	}
}

func TestPendingPublicationRejectsChangedTemporaryFile(t *testing.T) {
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("recovery should not request network") })
	task, err := e.Enqueue(context.Background(), Resource{URL: s.URL, Size: 4}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.State = "Finalizing"
	task.Committed = 4
	task.FinalSHA256 = digest("data")
	if err = os.WriteFile(task.TempPath, []byte("evil"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = e.save(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err == nil {
		t.Fatal("changed temporary file published")
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected final file")
	}
}
