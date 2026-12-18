package app

import (
	"context"
	"errors"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
	"testing"
	"time"
)

const (
	joinWait = 2 * time.Second
	joined   = 2
	checks   = 2
)

func TestCatalogShared(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	s, e := a.Store.CatalogSource(ctx)
	if e != nil {
		t.Fatal(e)
	}
	a.catalog.now = func() time.Time { return s.Due.Add(time.Second) }
	a.prefs.value.Library.Auto = true
	r.entered = make(chan struct{}, singleItem)
	r.release = make(chan struct{})
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, singleItem)
	go func() { done <- a.RefreshCatalog(c, false) }()
	<-r.entered
	other := make(chan error, singleItem)
	go func() { other <- a.RefreshCatalog(ctx, true) }()
	until := time.Now().Add(joinWait)
	for {
		a.catalog.mu.Lock()
		ok := a.catalog.runs[s.ID] != nil && a.catalog.runs[s.ID].waiters == joined
		a.catalog.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(until) {
			close(r.release)
			t.Fatal(store.ErrCatalogStale)
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if e = <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	close(r.release)
	if e = <-other; e != nil || r.calls.Load() != sourceRequests+checks {
		t.Fatal(e, r.calls.Load())
	}
}
func TestStalePreview(t *testing.T) {
	a, _, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	remove := func() {
		s, e := a.Store.CatalogSource(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if e = a.ChangeCatalog(ctx, s, true); e != nil {
			t.Fatal(e)
		}
	}
	remove()
	p, e := a.PreviewCatalog(ctx, github.ProjectCatalog)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.ConfirmCatalog(ctx, p); e != nil {
		t.Fatal(e)
	}
	remove()
	if e = a.ConfirmCatalog(ctx, p); !errors.Is(e, store.ErrCatalogStale) {
		t.Fatal(e)
	}
}

func TestCatalogTimeoutBackoff(t *testing.T) {
	a, reader, _ := setupCatalog(t)
	defer a.Close()
	s, err := a.Store.CatalogSource(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := s.Due.Add(time.Second)
	a.catalog.now = func() time.Time { return now }
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	run := &catalogRun{done: make(chan struct{}), cancel: cancel}
	a.catalog.runs = map[int64]*catalogRun{s.ID: run}
	a.prefs.value.Library.Auto = true
	a.syncCatalog(ctx, s, run, false)
	got, e := a.Store.CatalogSource(t.Context())
	if e != nil || !errors.Is(run.err, context.DeadlineExceeded) || !got.Success.Equal(s.Success) || !got.Due.Equal(now.Add(catalogDelay)) {
		t.Fatal(run.err, e, got)
	}
	n := reader.calls.Load()
	if e = a.RefreshCatalog(t.Context(), false); e != nil || reader.calls.Load() != n {
		t.Fatal(e)
	}
}
