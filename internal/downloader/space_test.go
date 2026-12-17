package downloader

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestInsufficientSpaceAfterHeadersStopsTransfer(t *testing.T) {
	if _, err := DiskUsage(t.TempDir()); errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	var calls atomic.Int32
	e, server, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(singleIncrement)
		w.Header().Set(headerContentLength, test4611686018427387904)
		if _, err := w.Write([]byte(testX)); err != nil {
			t.Error(err)
		}
	})
	task, err := e.Enqueue(t.Context(), Resource{URL: server.URL, Size: -unitStep}, path)
	if err != nil {
		t.Fatal(err)
	}
	err = e.RunQueued(t.Context(), task.ID, nil)
	if got := e.Tasks()[firstIndex]; !errors.Is(err, ErrDiskSpace) || got.State != StateFailed || got.Generation != sampleRevision1 || calls.Load() != singleIncrement {
		t.Fatalf(msgTaskRequestsErr, got, calls.Load(), err)
	}
}

func TestVolumeBudget(t *testing.T) {
	d := Volume{Available: reserveBytes + sampleSize4096}
	if _, err := d.budget(sampleSize4097); !errors.Is(err, ErrDiskSpace) {
		t.Fatal(err)
	}
	for _, remaining := range []int64{-unitStep, sampleSize4096, sampleCount1} {
		if n, err := d.budget(remaining); err != nil || n != sampleSize4096 {
			t.Fatal(n, err)
		}
	}
	if _, err := (Volume{Available: reserveBytes - unitStep}).budget(-unitStep); !errors.Is(err, ErrDiskSpace) {
		t.Fatal(err)
	}
}

func TestInsufficientSpaceDoesNotCreateTask(t *testing.T) {
	e, s, path := fixture(t, nil)
	v, err := DiskUsage(t.TempDir())
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil || v.Total == wantCount0 || v.Available > v.Total {
		t.Fatal(v, err)
	}
	if _, err = e.Enqueue(t.Context(), Resource{URL: s.URL, Size: bitUnit << wantCount62}, path); !errors.Is(err, ErrDiskSpace) || len(e.Tasks()) != emptyCount {
		t.Fatal(err, e.Tasks())
	}
}

const (
	singleIncrement = 1
)
