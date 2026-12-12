package downloader

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestSharedDownloadRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := new(Engine)
		e.SetBytesPerSecond(1024)
		limit := e.bandwidth.current.Load()
		start := time.Now()
		finished := make(chan time.Duration, 2)
		for range 2 {
			go func() {
				defer func() { finished <- time.Since(start) }()
				for range 16 {
					if err := limit.wait(t.Context(), 32); err != nil {
						t.Error(err)
					}
				}
			}()
		}
		if max(<-finished, <-finished) != time.Second {
			t.Fatal(msgIncorrectElapsedTime)
		}
		done := make(chan error, 2)
		ctx, cancel := context.WithCancel(t.Context())
		go func() { done <- limit.wait(ctx, 32) }()
		synctest.Wait()
		cancel()
		if <-done != context.Canceled {
			t.Fatal(msgCanceledWait)
		}
		go func() { done <- limit.wait(t.Context(), 32) }()
		synctest.Wait()
		e.SetBytesPerSecond(0)
		if err := <-done; err != nil || time.Since(start) != time.Second || e.bandwidth.current.Load() != nil {
			t.Fatal(msgLimitNotRemovedImmediately)
		}
	})
}

func TestUnlimitedAdmissionAndSharedRate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	started := make(chan struct{}, 4)
	serve := make(chan struct{})
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-serve:
			if _, err := io.Copy(w, bytes.NewReader(make([]byte, 4096))); err != nil {
				t.Error(err)
			}
		case <-r.Context().Done():
		}
	})
	e.SetMaxActive(2)
	e.SetBytesPerSecond(32768)
	done := make(chan error, 4)
	for i := range 4 {
		task, err := e.Enqueue(ctx, Resource{URL: s.URL + slash + strconv.Itoa(i), Size: 4096}, path+strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		go func() { done <- e.RunQueued(ctx, task.ID, nil) }()
	}
	for i := range 4 {
		if i == 2 {
			e.SetMaxActive(0)
		}
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	start := time.Now()
	close(serve)
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 440*time.Millisecond {
		t.Fatal(msgExpectedOneSharedLimitFor16KiBAt32KiBS, d)
	}
}
