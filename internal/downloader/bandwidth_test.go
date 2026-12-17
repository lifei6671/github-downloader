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
		e.SetBytesPerSecond(sampleSize1024)
		limit := e.bandwidth.current.Load()
		start := time.Now()
		finished := make(chan time.Duration, sampleCount2)
		for range sampleCount2 {
			go func() {
				defer func() { finished <- time.Since(start) }()
				for range sampleCount16 {
					if err := limit.wait(t.Context(), sampleCount32); err != nil {
						t.Error(err)
					}
				}
			}()
		}
		if max(<-finished, <-finished) != time.Second {
			t.Fatal(msgIncorrectElapsedTime)
		}
		done := make(chan error, sampleCount2)
		ctx, cancel := context.WithCancel(t.Context())
		go func() { done <- limit.wait(ctx, sampleCount32) }()
		synctest.Wait()
		cancel()
		if <-done != context.Canceled {
			t.Fatal(msgCanceledWait)
		}
		go func() { done <- limit.wait(t.Context(), sampleCount32) }()
		synctest.Wait()
		e.SetBytesPerSecond(sampleCount0)
		if err := <-done; err != nil || time.Since(start) != time.Second || e.bandwidth.current.Load() != nil {
			t.Fatal(msgLimitNotRemovedImmediately)
		}
	})
}

func TestUnlimitedAdmissionAndSharedRate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds8*time.Second)
	defer cancel()
	started := make(chan struct{}, sampleCount4)
	serve := make(chan struct{})
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-serve:
			if _, err := io.Copy(w, bytes.NewReader(make([]byte, sampleSize4096))); err != nil {
				t.Error(err)
			}
		case <-r.Context().Done():
		}
	})
	e.SetMaxActive(sampleCount2)
	e.SetBytesPerSecond(sampleSize32768)
	done := make(chan error, sampleCount4)
	for i := range sampleCount4 {
		task, err := e.Enqueue(ctx, Resource{URL: s.URL + slash + strconv.Itoa(i), Size: sampleBytes4096}, path+strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		go func() { done <- e.RunQueued(ctx, task.ID, nil) }()
	}
	for i := range sampleCount4 {
		if i == wantCount2 {
			e.SetMaxActive(sampleCount0)
		}
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	start := time.Now()
	close(serve)
	for range sampleCount4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < testMilliseconds440*time.Millisecond {
		t.Fatal(msgExpectedOneSharedLimitFor16KiBAt32KiBS, d)
	}
}
