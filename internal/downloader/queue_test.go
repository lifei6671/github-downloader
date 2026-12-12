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

func TestRunQueuedAdmissionAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const count = 8
	var ids [count]string
	var released [count]chan struct{}
	var done [count]chan error
	started := make(chan int, count)
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Path[1:])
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
	e.SetMaxActive(2)
	for i := range count {
		task, err := e.Enqueue(ctx, Resource{URL: s.URL + slash + strconv.Itoa(i), Size: 2}, fmt.Sprintf(testRunQueuedAdmissionAndCancellation, path, i))
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
		released[i] = make(chan struct{})
		done[i] = make(chan error, 1)
	}
	if !e.HasWork() {
		t.Fatal(msgNewlyQueuedDownloadsMustBlockAnUnconfirmedQuit)
	}
	run := func(i int, wait bool) {
		t.Helper()
		queued := make(chan struct{}, 1)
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
	for i := range 2 {
		run(i, false)
		expect(i)
	}
	for i := 2; i < count; i++ {
		run(i, true)
	}
	for _, i := range []int{0, 2} {
		if err := e.RunQueued(ctx, ids[i], nil); err != nil {
			t.Fatalf(msgDuplicateAdmission, err)
		}
	}
	if err := e.Stop(ids[2]); err != nil {
		t.Fatal(err)
	}
	finish(2, context.Canceled)
	if err := e.Cancel(ctx, ids[4]); err != nil {
		t.Fatal(err)
	}
	finish(4, context.Canceled)
	e.SetMaxActive(3)
	expect(3)
	close(released[0])
	finish(0, nil)
	expect(5)
	e.SetMaxActive(2)
	close(released[3])
	finish(3, nil)
	if err := e.Run(ctx, ids[2], nil); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	close(released[1])
	finish(1, nil)
	expect(6)
	e.Shutdown()
	for _, i := range []int{5, 6, 7} {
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
		if recoverable[id] != (i >= 5) {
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
	if len(started) > 0 {
		t.Fatal(msgUnexpectedExtraHTTPTransfer)
	}
}

func TestQueuedProgressNotDurable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
	task, err := e.Enqueue(ctx, Resource{URL: s.URL, Size: 8}, path)
	if err != nil {
		t.Fatal(err)
	}
	var sampled, checked bool
	err = e.RunQueued(ctx, task.ID, func(snapshot Task) {
		if snapshot != e.Tasks()[0] {
			t.Errorf(msgInconsistentSnapshot, snapshot)
		}
		if snapshot.State == StateDownloading && snapshot.Transferred == 4 {
			if !e.HasWork() {
				t.Error(msgMissingActiveDownload)
			}
			if snapshot.Committed != 0 {
				t.Error(msgTransientSampleAdvancedCheckpoint)
			}
			time.AfterFunc(300*time.Millisecond, func() { close(second) })
		}
		if snapshot.State == StateDownloading && snapshot.Transferred == 8 {
			sampled = snapshot.BytesPerSecond > 0
			data, err := json.Marshal(snapshot)
			if err != nil || bytes.Contains(data, []byte(testBytesPerSecond)) || bytes.Contains(data, []byte(testTransferred)) || bytes.Contains(data, []byte(testVerifiedBytes)) {
				t.Errorf(msgUnexpectedDurableSnapshot, data, err)
			}
		}
		if snapshot.State == StateVerifying && snapshot.VerifiedBytes == 8 {
			checked = snapshot.Committed == 8 && snapshot.BytesPerSecond == 0
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	final := e.Tasks()[0]
	if !sampled || !checked || final.State != StateCompleted || final.Committed != 8 || final.BytesPerSecond != 0 || final.VerifiedBytes != 0 || final.Transferred != 0 {
		t.Fatalf(msgDownloadedVerifiedTask, sampled, checked, final)
	}
}

func TestDesktopExitResumesCheckedPrefix(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
	task, err := e.EnqueueIn(ctx, Resource{URL: s.URL, Size: 8}, filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Enqueue(ctx, Resource{URL: s.URL, Size: 8}, path+extCli); err != nil {
		t.Fatal(err)
	}
	err = e.RunQueued(exitCtx, task.ID, func(t Task) {
		if t.Transferred == 4 {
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
	if len(pending) != 1 || pending[0].ID != task.ID || pending[0].Committed != 4 {
		t.Fatalf(msgUnexpectedStartupWork, pending)
	}
	if err := next.RunQueued(ctx, pending[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != testAbcdefgh || len(next.StartupTasks()) != 0 {
		t.Fatalf(msgPublishedErr, data, err)
	}
}

func TestStartupAdmissionPrecedesWorkerScheduling(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, testOk); err != nil {
			t.Error(err)
		}
	})
	for i := range 3 {
		task, err := e.EnqueueIn(ctx, Resource{URL: s.URL, Size: 2}, filepath.Dir(path), strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		task.CreatedAt = time.Unix(int64(i+1), 0)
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
	next.SetMaxActive(2)
	tasks := next.StartupTasks()
	if len(tasks) != 3 || filepath.Base(tasks[2].Path) != "2" {
		t.Fatalf(msgUnexpectedStartupWork, tasks)
	}
	var runs []func() error
	queued := make(chan struct{}, 1)
	for _, task := range tasks {
		runs = append(runs, next.PrepareQueued(ctx, task.ID, func(snapshot Task) {
			if snapshot.State == StateQueued && snapshot.ID == tasks[2].ID {
				queued <- struct{}{}
			}
		}))
	}
	// Schedule the newest worker first. The older two already own both slots.
	done := make(chan error, 1)
	go func() { done <- runs[2]() }()
	select {
	case <-queued:
	case err := <-done:
		t.Errorf("newest task bypassed the queue: %v", err)
		done = nil
	case <-ctx.Done():
		t.Error(ctx.Err())
	}
	for _, run := range runs[:2] {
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
	task, err := e.EnqueueIn(ctx, Resource{URL: s.URL, Size: 2}, filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RunQueued(ctx, task.ID, nil); err == nil {
		t.Fatal(msgExpectedFailure)
	}
	if failed := e.Tasks()[0]; failed.ResumeOnStartup || failed.State != StateFailed {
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
	if tasks := next.StartupTasks(); len(tasks) != 0 {
		t.Fatalf(msgUnexpectedRestart, tasks)
	}
}
