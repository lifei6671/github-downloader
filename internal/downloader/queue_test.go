package downloader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

const queuedTaskCount = 8

func TestRunQueuedAdmissionAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds10*time.Second)
	defer cancel()
	var ids [queuedTaskCount]string
	var released [queuedTaskCount]chan struct{}
	var done [queuedTaskCount]chan error
	started := make(chan int, queuedTaskCount)
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Path[secondIndex:])
		if err != nil {
			t.Error(err)
			return
		}
		started <- id
		select {
		case <-released[id]:
			if _, err := fmt.Fprint(w, testOk); err != nil {
				t.Error(err)
			}
		case <-r.Context().Done():
		}
	})
	e.SetMaxActive(sampleCount2)
	for i := range queuedTaskCount {
		task, err := e.Enqueue(ctx, Resource{URL: s.URL + slash + strconv.Itoa(i), Size: sampleBytes2}, fmt.Sprintf(testRunQueuedAdmissionAndCancellation, path, i))
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
		released[i] = make(chan struct{})
		done[i] = make(chan error, signalBuffer)
	}
	if !e.HasWork() {
		t.Fatal(msgNewlyQueuedDownloadsMustBlockAnUnconfirmedQuit)
	}
	run := func(i int, wait bool) {
		t.Helper()
		queued := make(chan struct{}, signalBuffer)
		go func() {
			done[i] <- e.RunQueued(ctx, ids[i], func(task Task) {
				if task.State == StateQueued {
					queued <- struct{}{}
				}
			})
		}()
		if wait {
			select {
			case <-queued:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case n := <-started:
				t.Fatalf(msgStartedWhileFull, n)
			case err := <-done[i]:
				t.Fatalf(msgDidNotWait, err)
			}
		}
	}
	expect := func(id int) {
		t.Helper()
		select {
		case n := <-started:
			if n != id {
				t.Fatalf(msgStartedWant, n, id)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	finish := func(i int, want error) {
		t.Helper()
		select {
		case err := <-done[i]:
			if !errors.Is(err, want) {
				t.Fatalf(msgWorkerErrorWant, i, err, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	for i := range sampleCount2 {
		run(i, false)
		expect(i)
	}
	for i := sampleCount2; i < queuedTaskCount; i++ {
		run(i, true)
	}
	for _, i := range []int{sampleCount0, sampleCount2} {
		if err := e.RunQueued(ctx, ids[i], nil); err != nil {
			t.Fatalf(msgDuplicateAdmission, err)
		}
	}
	if err := e.Stop(ids[thirdIndex]); err != nil {
		t.Fatal(err)
	}
	finish(sampleCount2, context.Canceled)
	if err := e.Cancel(ctx, ids[fifthIndex]); err != nil {
		t.Fatal(err)
	}
	finish(sampleCount4, context.Canceled)
	e.SetMaxActive(sampleCount3)
	expect(sampleCount3)
	close(released[firstIndex])
	finish(sampleCount0, nil)
	expect(sampleCount5)
	e.SetMaxActive(sampleCount2)
	close(released[fourthIndex])
	finish(sampleCount3, nil)
	if err := e.Run(ctx, ids[thirdIndex], nil); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	close(released[secondIndex])
	finish(sampleCount1, nil)
	expect(sampleCount6)
	e.Shutdown()
	for _, i := range []int{sampleCount5, sampleCount6, sampleCount7} {
		finish(i, context.Canceled)
	}
	if e.HasWork() {
		t.Fatal(msgPausedCanceledAndCompletedTasksShouldNotPromptOnE)
	}
	reopened, err := New(ctx, e.db, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	recoverable := map[string]bool{}
	for _, task := range reopened.StartupTasks() {
		recoverable[task.ID] = true
	}
	for i, id := range ids {
		if recoverable[id] != (i >= wantCount5) {
			t.Errorf(msgTaskRestart, i, recoverable[id])
		}
	}
	states := map[string]string{}
	for _, task := range e.Tasks() {
		states[task.ID] = task.State
	}
	for i, want := range []string{StateCompleted, StateCompleted, StatePaused, StateCompleted, StateCanceled, StatePaused, StatePaused, StatePaused} {
		if states[ids[i]] != want {
			t.Errorf(msgTaskStateWant, i, states[ids[i]], want)
		}
	}
	if len(started) > emptyCount {
		t.Fatal(msgUnexpectedExtraHTTPTransfer)
	}
}

func TestQueuedProgressNotDurable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds5*time.Second)
	defer cancel()
	second := make(chan struct{})
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerContentLength, test8)
		if _, err := fmt.Fprint(w, testAbcd); err != nil {
			t.Error(err)
		}
		w.(http.Flusher).Flush()
		select {
		case <-second:
			if _, err := fmt.Fprint(w, testEfgh); err != nil {
				t.Error(err)
			}
		case <-r.Context().Done():
		}
	})
	task, err := e.Enqueue(ctx, Resource{URL: s.URL, Size: sampleBytes8}, path)
	if err != nil {
		t.Fatal(err)
	}
	var sampled, checked bool
	err = e.RunQueued(ctx, task.ID, func(snapshot Task) {
		if snapshot != e.Tasks()[firstIndex] {
			t.Errorf(msgInconsistentSnapshot, snapshot)
		}
		if snapshot.State == StateDownloading && snapshot.Transferred == wantCount4 {
			if !e.HasWork() {
				t.Error(msgMissingActiveDownload)
			}
			if snapshot.Committed != sampleBytes0 {
				t.Error(msgTransientSampleAdvancedCheckpoint)
			}
			time.AfterFunc(testMilliseconds300*time.Millisecond, func() { close(second) })
		}
		if snapshot.State == StateDownloading && snapshot.Transferred == wantCount8 {
			sampled = snapshot.BytesPerSecond > wantCount0
			data, err := json.Marshal(snapshot)
			if err != nil || bytes.Contains(data, []byte(testBytesPerSecond)) || bytes.Contains(data, []byte(testTransferred)) || bytes.Contains(data, []byte(testVerifiedBytes)) {
				t.Errorf(msgUnexpectedDurableSnapshot, data, err)
			}
		}
		if snapshot.State == StateVerifying && snapshot.VerifiedBytes == sampleBytes8 {
			checked = snapshot.Committed == sampleBytes8 && snapshot.BytesPerSecond == wantCount0
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	final := e.Tasks()[firstIndex]
	if !sampled || !checked || final.State != StateCompleted || final.Committed != sampleBytes8 || final.BytesPerSecond != wantCount0 || final.VerifiedBytes != sampleBytes0 || final.Transferred != wantCount0 {
		t.Fatalf(msgDownloadedVerifiedTask, sampled, checked, final)
	}
}

func TestDesktopExitResumesCheckedPrefix(t *testing.T) {
	checkExitResume(t, emptyString)
}

func TestCatalogExitResume(t *testing.T) {
	checkExitResume(t, digest(testAbcdefgh))
}

func checkExitResume(t *testing.T, lock string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds5*time.Second)
	defer cancel()
	exitCtx, exit := context.WithCancel(ctx)
	defer exit()
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(headerETag, quotedV1)
		if exitCtx.Err() == nil {
			w.Header().Set(headerContentLength, test8)
			if _, err := fmt.Fprint(w, testAbcd); err != nil {
				t.Error(err)
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		if r.Header.Get(headerRange) != testBytes4 || r.Header.Get(headerIfRange) != quotedV1 {
			t.Errorf(msgResumeHeaders, r.Header)
		}
		w.Header().Set(headerContentRange, testBytes478)
		w.WriteHeader(http.StatusPartialContent)
		if _, err := fmt.Fprint(w, testEfgh); err != nil {
			t.Error(err)
		}
	})
	task, err := e.EnqueueIn(ctx, Resource{URL: s.URL, Size: sampleBytes8}, filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	if lock != emptyString {
		task.CatalogOrigin = sampleCatalogOrigin
		task.ExpectedSHA256 = lock
		if err = e.save(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Enqueue(ctx, Resource{URL: s.URL, Size: sampleBytes8}, path+extCli); err != nil {
		t.Fatal(err)
	}
	err = e.RunQueued(exitCtx, task.ID, func(t Task) {
		if t.Transferred == wantCount4 {
			exit()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf(msgExit, err)
	}
	e.Shutdown()
	next, err := New(ctx, e.db, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Shutdown()
	pending := next.StartupTasks()
	if len(pending) != singleItem || pending[firstIndex].ID != task.ID || pending[firstIndex].Committed != sampleBytes4 {
		t.Fatalf(msgUnexpectedStartupWork, pending)
	}
	if err := next.RunQueued(ctx, pending[firstIndex].ID, nil); err != nil {
		t.Fatal(err)
	}
	if lock != emptyString {
		for _, finished := range next.Tasks() {
			if finished.ID == task.ID && (!finished.CatalogVerified() || finished.Verified()) {
				t.Fatal(finished)
			}
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != testAbcdefgh || len(next.StartupTasks()) != emptyCount {
		t.Fatalf(msgPublishedErr, data, err)
	}
}

func TestStartupAdmissionPrecedesWorkerScheduling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds5*time.Second)
	defer cancel()
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, testOk); err != nil {
			t.Error(err)
		}
	})
	for i := range sampleCount3 {
		task, err := e.EnqueueIn(ctx, Resource{URL: s.URL, Size: sampleBytes2}, filepath.Dir(path), strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		task.CreatedAt = time.Unix(int64(i+indexStep), timeField0)
		if err := e.save(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	e.Shutdown()
	next, err := New(ctx, e.db, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Shutdown()
	next.SetMaxActive(sampleCount2)
	tasks := next.StartupTasks()
	if len(tasks) != wantCount3 || filepath.Base(tasks[thirdIndex].Path) != text2 {
		t.Fatalf(msgUnexpectedStartupWork, tasks)
	}
	var runs []func() error
	queued := make(chan struct{}, signalBuffer)
	for _, task := range tasks {
		runs = append(runs, next.PrepareQueued(ctx, task.ID, func(snapshot Task) {
			if snapshot.State == StateQueued && snapshot.ID == tasks[thirdIndex].ID {
				queued <- struct{}{}
			}
		}))
	}
	// Schedule the newest worker first. The older two already own both slots.
	done := make(chan error, signalBuffer)
	go func() { done <- runs[thirdIndex]() }()
	select {
	case <-queued:
	case err := <-done:
		t.Errorf(msgNewestTaskBypassedTheQueueV, err)
		done = nil
	case <-ctx.Done():
		t.Error(ctx.Err())
	}
	for _, run := range runs[:sampleCount2] {
		if err := run(); err != nil {
			t.Error(err)
		}
	}
	if done != nil {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestStartupSkipsFailedAndLegacyPaused(t *testing.T) {
	ctx := t.Context()
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	task, err := e.EnqueueIn(ctx, Resource{URL: s.URL, Size: sampleBytes2}, filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RunQueued(ctx, task.ID, nil); err == nil {
		t.Fatal(msgExpectedFailure)
	}
	if failed := e.Tasks()[firstIndex]; failed.ResumeOnStartup || failed.State != StateFailed {
		t.Fatalf(msgFailedTask, failed)
	}
	legacy := Task{ID: testOld, State: StatePaused}
	if err := e.save(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	next, err := New(ctx, e.db, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	if tasks := next.StartupTasks(); len(tasks) != emptyCount {
		t.Fatalf(msgUnexpectedRestart, tasks)
	}
}

const (
	msgNewestTaskBypassedTheQueueV = "newest task bypassed the queue: %v"
	text2                          = "2"
	timeField0                     = 0
)
