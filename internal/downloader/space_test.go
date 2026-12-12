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
		calls.Add(1)
		w.Header().Set(headerContentLength, test4611686018427387904)
		if _, err := w.Write([]byte(testX)); err != nil {
			t.Error(err)
		}
	})
	task, err := e.Enqueue(t.Context(), Resource{URL: server.URL, Size: -1}, path)
	if err != nil {
		t.Fatal(err)
	}
	err = e.RunQueued(t.Context(), task.ID, nil)
	if got := e.Tasks()[0]; !errors.Is(err, ErrDiskSpace) || got.State != StateFailed || got.Generation != 1 || calls.Load() != 1 {
		t.Fatalf(msgTaskRequestsErr, got, calls.Load(), err)
	}
}

func TestVolumeBudget(t *testing.T) {
	d := Volume{Available: reserveBytes + 4096}
	if _, err := d.budget(4097); !errors.Is(err, ErrDiskSpace) {
		t.Fatal(err)
	}
	for _, remaining := range []int64{-1, 4096, 1} {
		if n, err := d.budget(remaining); err != nil || n != 4096 {
			t.Fatal(n, err)
		}
	}
	if _, err := (Volume{Available: reserveBytes - 1}).budget(-1); !errors.Is(err, ErrDiskSpace) {
		t.Fatal(err)
	}
}

func TestInsufficientSpaceDoesNotCreateTask(t *testing.T) {
	e, s, path := fixture(t, nil)
	v, err := DiskUsage(t.TempDir())
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil || v.Total == 0 || v.Available > v.Total {
		t.Fatal(v, err)
	}
	if _, err = e.Enqueue(t.Context(), Resource{URL: s.URL, Size: 1 << 62}, path); !errors.Is(err, ErrDiskSpace) || len(e.Tasks()) != 0 {
		t.Fatal(err, e.Tasks())
	}
}
