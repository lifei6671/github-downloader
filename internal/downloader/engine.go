// Package downloader implements sequential downloads and durable prefix recovery.
package downloader

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type Resource struct {
	RepositoryID int64
	ReleaseID    int64
	Prerelease   bool `json:",omitempty"`
	Owner        string
	Repo         string
	Tag          string
	URL          string
	Size         int64
	SHA256       string
	AssetID      int64
	UpdatedAt    string
	DigestSource string
}

// TransferStep is transient, never part of the persisted task lifecycle.
type TransferStep uint8

const (
	CheckingPrefix TransferStep = iota + 1
	Resuming
	Reconnecting
	SwitchingRoute
)

type Task struct {
	ID           string
	CreatedAt    time.Time
	CompletedAt  time.Time
	Resource     Resource
	Path         string
	TempPath     string
	Generation   int
	State        string
	Committed    int64
	PrefixSHA256 string
	Validator    string
	FinalSHA256  string
	Error        string
	Source       string
	// Desktop queue intent survives exit, but never an explicit pause.
	ResumeOnStartup bool `json:",omitempty"`
	// A rejected download must stay on official paths across pauses and restarts.
	OfficialOnly bool `json:",omitempty"`
	// A length learned from the response belongs to this generation only.
	SizeInferred bool `json:",omitempty"`
	// Live samples never change a durable checkpoint.
	Transferred    int64        `json:"-"`
	BytesPerSecond int64        `json:"-"`
	VerifiedBytes  int64        `json:"-"`
	Step           TransferStep `json:"-"`
}

type running struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
	ready  chan struct{}
	live   *Task
}

func (t Task) Verified() bool {
	r := t.Resource
	return t.State == StateCompleted && len(r.SHA256) == 64 && r.SHA256 == t.FinalSHA256 && (r.DigestSource == sourceOfficialAPI || r.DigestSource == sourceOfficialWeb)
}

type Engine struct {
	enqueueMu sync.Mutex // serialize automatic destination selection through task persistence
	mu        sync.Mutex
	maxActive int
	bandwidth bandwidth
	db        *store.Store
	http      HTTPDoer
	tasks     map[string]Task
	running   map[string]*running // includes pending admissions
	waiting   []string
	stopping  map[string]bool
	closed    bool
}

func New(ctx context.Context, db *store.Store, http HTTPDoer) (*Engine, error) {
	e := &Engine{db: db, http: http, maxActive: 3, tasks: map[string]Task{}, running: map[string]*running{}, stopping: map[string]bool{}}
	rows, err := db.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	for _, data := range rows {
		var t Task
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, err
		}
		if t.State == StateCanceled && t.Error == codeTemporaryCleanupFailed && cleanupCanceledTemp(t) == nil {
			t.Error = emptyString
			if err := db.SaveTask(ctx, t.ID, t); err != nil {
				return nil, err
			}
		}
		if t.State == StateCompleted && t.Error == codeTemporaryCleanupFailed {
			// An unavailable volume must not prevent other tasks from loading.
			if err := cleanupPublishedTemp(ctx, t); err == nil {
				t.Error = emptyString
				if err := db.SaveTask(ctx, t.ID, t); err != nil {
					return nil, err
				}
			}
		}
		if t.State != StateCompleted && t.State != StateCanceled && t.State != StateFailed {
			if t.State != StateFinalizing {
				t.State = StatePaused
			}
		}
		e.tasks[t.ID] = t
	}
	return e, nil
}

// StartupTasks returns interrupted desktop work only. Legacy pauses have
// no recorded cause, so those require an explicit resume.
func (e *Engine) StartupTasks() []Task {
	tasks := slices.DeleteFunc(e.Tasks(), func(t Task) bool {
		return !t.ResumeOnStartup || (t.State != StatePaused && t.State != StateFinalizing)
	})
	slices.SortStableFunc(tasks, func(a, b Task) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return tasks
}

// HasWork includes workers waiting for admission and newly enqueued tasks
// whose worker has not yet started. Paused and historical records are idle.
func (e *Engine) HasWork() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.running) != 0 {
		return true
	}
	for _, task := range e.tasks {
		if task.State == StateQueued {
			return true
		}
	}
	return false
}

func (e *Engine) Tasks() []Task {
	e.mu.Lock()
	defer e.mu.Unlock()
	var tasks []Task
	for _, t := range e.tasks {
		if r := e.running[t.ID]; r != nil && r.live != nil {
			t = *r.live
		}
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks
}

func (e *Engine) save(ctx context.Context, t Task) error {
	if err := e.db.SaveTask(ctx, t.ID, t); err != nil {
		return err
	}
	e.mu.Lock()
	e.tasks[t.ID] = t
	if r := e.running[t.ID]; r != nil {
		r.live = nil
	}
	e.mu.Unlock()
	return nil
}

func (e *Engine) Enqueue(ctx context.Context, r Resource, path string) (Task, error) {
	return e.enqueue(ctx, r, path, false)
}

func (e *Engine) enqueue(ctx context.Context, r Resource, path string, desktop bool) (Task, error) {
	if r.URL == emptyString || r.Size < -1 {
		return Task{}, errors.New(errMsgInvalidResource)
	}
	if r.SHA256 != emptyString {
		b, err := hex.DecodeString(r.SHA256)
		if err != nil || len(b) != 32 {
			return Task{}, errors.New(errMsgInvalidSHA256)
		}
		r.SHA256 = strings.ToLower(r.SHA256)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return Task{}, err
	}
	if _, err := os.Lstat(absolute); err == nil {
		return Task{}, errors.New(errMsgDestinationAlreadyExists)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Task{}, err
	}
	if _, err := os.Stat(filepath.Dir(absolute)); err != nil {
		return Task{}, err
	}
	if _, err := writeBudget(absolute, r.Size); err != nil {
		return Task{}, err
	}
	id := rand.Text()
	t := Task{ID: id, ResumeOnStartup: desktop, CreatedAt: time.Now().UTC(), Resource: r, Path: absolute, Generation: 1, State: StateQueued, PrefixSHA256: emptyHash()}
	t.TempPath = tempPath(t)
	return t, e.save(ctx, t)
}

func tempPath(t Task) string {
	return filepath.Join(filepath.Dir(t.Path), tempFilePrefix+t.ID+generationPrefix+strconv.Itoa(t.Generation)+extPart)
}
func emptyHash() string { sum := sha256.Sum256(nil); return hex.EncodeToString(sum[:]) }

var errManualPause = errors.New(errMsgDownloadPausedByUser)

// Stop cancels a worker and waits until all writes and checkpoints have stopped.
func (e *Engine) Stop(id string) error {
	e.mu.Lock()
	r, ok := e.running[id]
	e.mu.Unlock()
	if ok {
		r.cancel(errManualPause)
		<-r.done
	}
	return nil
}
func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.closed = true
	var workers []*running
	for _, r := range e.running {
		workers = append(workers, r)
		r.cancel(nil)
	}
	e.mu.Unlock()
	for _, r := range workers {
		<-r.done
	}
}

// ErrCapacity leaves the task untouched so its caller can queue it.
var ErrCapacity = errors.New(errMsgActiveDownloadLimitReached)

// SetMaxActive changes admission only. Zero removes the task limit, not network budgets.
func (e *Engine) SetMaxActive(n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if n != 0 {
		n = min(3, max(2, n))
	}
	e.maxActive = n
	e.admitLocked()
}

// A waiting caller owns its goroutine and context; the engine only grants
// slots. Dequeuing reserves the slot before the caller can start its transfer.
func (e *Engine) admitLocked() {
	for !e.closed && len(e.waiting) > 0 && (e.maxActive == 0 || len(e.running)-len(e.waiting) < e.maxActive) {
		id := e.waiting[0]
		e.waiting[0] = emptyString
		e.waiting = e.waiting[1:]
		close(e.running[id].ready)
	}
}

// ClearCompleted forgets indexed task snapshots. It never deletes user files.
func (e *Engine) ClearCompleted(ctx context.Context) error {
	e.mu.Lock()
	var ids []string
	var pending []Task
	for id, task := range e.tasks {
		if _, active := e.running[id]; !active && task.State == StateCompleted {
			if task.Error == codeTemporaryCleanupFailed {
				pending = append(pending, task)
			} else {
				ids = append(ids, id)
			}
		}
	}
	e.mu.Unlock()
	var cleanupErr error
	for _, task := range pending {
		if err := cleanupPublishedTemp(ctx, task); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
			continue
		}
		ids = append(ids, task.ID)
	}
	removed, err := e.db.ClearIndexedTasks(ctx, ids)
	if err != nil {
		return errors.Join(cleanupErr, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range removed {
		delete(e.tasks, id)
	}
	return cleanupErr
}

func (e *Engine) Run(ctx context.Context, id string, progress func(Task)) error {
	// Keep the original immediate-run callback's live offset for CLI callers.
	if progress != nil {
		notify := progress
		progress = func(t Task) {
			t.Committed = max(t.Committed, t.Transferred)
			notify(t)
		}
	}
	return e.prepareRun(ctx, id, progress, false, false)()
}

// RunQueued waits for admission in FIFO order. A duplicate start is a no-op.
// Transferred is live while Committed is the last synchronized offset.
func (e *Engine) RunQueued(ctx context.Context, id string, progress func(Task)) error {
	return e.PrepareQueued(ctx, id, progress)()
}

// PrepareQueued reserves a place in FIFO order before the caller dispatches
// background work. The caller must run the returned function exactly once,
// even after cancellation, to release the reservation.
func (e *Engine) PrepareQueued(ctx context.Context, id string, progress func(Task)) func() error {
	return e.prepareQueued(ctx, id, progress, false)
}

// PrepareRestartQueued discards a retained prefix only on explicit request.
func (e *Engine) PrepareRestartQueued(ctx context.Context, id string, progress func(Task)) func() error {
	return e.prepareQueued(ctx, id, progress, true)
}

func (e *Engine) prepareQueued(ctx context.Context, id string, progress func(Task), restart bool) func() error {
	return e.prepareRun(ctx, id, func(snapshot Task) {
		e.mu.Lock()
		e.running[id].live = &snapshot
		e.mu.Unlock()
		if progress != nil {
			progress(snapshot)
		}
	}, true, restart)
}

func (e *Engine) prepareRun(ctx context.Context, id string, progress func(Task), queue, restart bool) func() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.tasks[id]
	if !ok {
		return func() error { return errors.New(errMsgUnknownTask) }
	}
	if e.closed || e.stopping[id] {
		return func() error { return errors.New(errMsgTaskControllerIsStopping) }
	}
	if _, ok := e.running[id]; ok {
		if queue {
			return func() error { return nil }
		}
		return func() error { return errors.New(errMsgTaskAlreadyRunning) }
	}
	if t.State == StateCompleted || t.State == StateCanceled {
		return func() error { return errors.New(errMsgTaskIsFinished) }
	}
	restart = restart && t.State == StateFailed && t.Error == network.ErrNoRange.Error()
	if !queue && e.maxActive != 0 && len(e.running) >= e.maxActive {
		return func() error { return ErrCapacity }
	}
	ctx, cancel := context.WithCancelCause(ctx)
	worker := &running{cancel: cancel, done: make(chan struct{}), ready: make(chan struct{})}
	e.running[id] = worker
	e.waiting = append(e.waiting, id)
	e.admitLocked()
	waiting := len(e.waiting) > 0
	return func() error { return e.run(ctx, t, worker, progress, queue, waiting, restart) }
}

func (e *Engine) run(ctx context.Context, t Task, worker *running, progress func(Task), queue, waiting, restart bool) error {
	id := t.ID
	defer func() {
		worker.cancel(nil)
		e.mu.Lock()
		if i := slices.Index(e.waiting, id); i >= 0 {
			e.waiting = slices.Delete(e.waiting, i, i+1)
		}
		delete(e.running, id)
		close(worker.done)
		e.admitLocked()
		e.mu.Unlock()
	}()
	if queue && !t.ResumeOnStartup {
		t.ResumeOnStartup = true
		if t.State != StateFinalizing {
			t.State = StateQueued
		}
		t.Error = emptyString
		if err := e.save(context.WithoutCancel(ctx), t); err != nil {
			return err
		}
	}
	if waiting {
		snapshot := t
		snapshot.State = StateQueued
		snapshot.Error = emptyString
		progress(snapshot)
		select {
		case <-worker.ready:
		case <-ctx.Done():
		}
	}
	err := ctx.Err()
	if err == nil && restart {
		err = e.reset(ctx, &t)
	}
	if err == nil {
		if queue && t.State != StateFinalizing {
			snapshot := t
			snapshot.State = StateResolving
			snapshot.Error = emptyString
			progress(snapshot)
		}
		var order network.AssetOrder
		if client, ok := e.http.(interface{ AssetOrder() network.AssetOrder }); ok {
			order = client.AssetOrder()
		}
		err = e.transfer(ctx, &t, progress, 0, network.AssetPolicy{SHA256: t.Resource.SHA256, Order: order})
	}
	if err != nil {
		t.ResumeOnStartup = queue && errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled) && context.Cause(ctx) != errManualPause
		if t.State == StateFinalizing || t.State == StateCompleted {
			t.Error = taskReason(err)
		} else if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			t.State = StatePaused
			t.Error = emptyString
		} else {
			t.State = StateFailed
			t.Error = taskReason(err)
		}
		saveErr := e.save(context.WithoutCancel(ctx), t)
		return errors.Join(err, saveErr)
	}
	return nil
}

func (e *Engine) reset(ctx context.Context, t *Task) error {
	old := t.TempPath
	t.Generation++
	t.TempPath = tempPath(*t)
	t.Committed = 0
	t.PrefixSHA256 = emptyHash()
	t.Validator = emptyString
	t.FinalSHA256 = emptyString
	// Older web tasks predate SizeInferred. The HTML provider never supplies
	// a length, so a stored relay length is not release metadata either.
	if t.SizeInferred || (t.Resource.DigestSource == sourceOfficialWeb && network.RelayName(t.Source) != emptyString) {
		t.Resource.Size = -1
		t.SizeInferred = false
	}
	t.Source = emptyString
	t.State = StateResolving
	if err := e.save(ctx, *t); err != nil {
		return err
	}
	if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf(errMsgRemovePreviousTemporaryFile, err)
	}
	return nil
}

func (e *Engine) transfer(ctx context.Context, t *Task, progress func(Task), restarts int, policy network.AssetPolicy) (returnErr error) {
	if restarts >= 3 {
		return errors.New(errMsgResourceRestartLimitReached)
	}
	if t.State == StateFinalizing {
		if _, err := os.Lstat(t.TempPath); err == nil {
			matched, checkErr := matchesFile(ctx, *t, t.TempPath)
			if checkErr != nil {
				return checkErr
			}
			if !matched {
				return errors.New(errMsgPendingPublicationFileFailedVerification)
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return e.publish(ctx, t)
	}
	// A relay can be rejected before we have a digest. Its source belongs to
	// the rejected generation and is cleared by reset, including after restart.
	rejectedRelay := t.OfficialOnly && network.RelayName(t.Source) != emptyString
	if rejectedRelay || (t.FinalSHA256 != emptyString && t.Resource.SHA256 != emptyString && t.FinalSHA256 != t.Resource.SHA256) {
		t.OfficialOnly = true
		if err := e.reset(ctx, t); err != nil {
			return err
		}
	}
	notify := func(step TransferStep) {
		if progress != nil {
			snapshot := *t
			snapshot.State, snapshot.Error, snapshot.Step = StateResolving, emptyString, step
			progress(snapshot)
		}
	}
	// Prefix validation also reconstructs the incremental hash state.
	h := sha256.New()
	f, err := os.OpenFile(t.TempPath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	// Close before restarting or publishing, including on Windows.
	closeTemp := func() error {
		if f == nil {
			return nil
		}
		file := f
		f = nil
		return file.Close()
	}
	defer func() {
		if closeErr := closeTemp(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New(errMsgTemporaryPathIsNotARegularFile)
	}
	if t.Committed > 0 {
		notify(CheckingPrefix)
		_, err = io.CopyN(h, f, t.Committed)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
	}
	valid := err == nil && hex.EncodeToString(h.Sum(nil)) == t.PrefixSHA256 && (t.Committed == 0 || t.Validator != emptyString || t.Resource.SHA256 != emptyString)
	if !valid {
		if closeErr := closeTemp(); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		if err := e.reset(ctx, t); err != nil {
			return err
		}
		return e.transfer(ctx, t, progress, restarts+1, policy)
	}
	if err = f.Truncate(t.Committed); err != nil {
		return err
	}
	if _, err = f.Seek(t.Committed, io.SeekStart); err != nil {
		return err
	}
	finish := func() error {
		if err := e.verify(ctx, t, f, progress); err != nil {
			return err
		}
		if err := closeTemp(); err != nil {
			return err
		}
		t.State = StateFinalizing
		if err := e.save(ctx, *t); err != nil {
			return err
		}
		return e.publish(ctx, t)
	}
	if t.Resource.Size >= 0 && t.Committed == t.Resource.Size {
		return finish()
	}
	policy.OfficialOnly = t.OfficialOnly
	policy.OnSwitch = func() { notify(SwitchingRoute) }
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		requestCtx, cancel := context.WithCancel(ctx)
		req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, t.Resource.URL, nil)
		if err != nil {
			cancel()
			return err
		}
		req.Header.Set(headerAcceptEncoding, identityEncoding)
		if t.Committed > 0 {
			req.Header.Set(headerRange, fmt.Sprintf(rangeFormat, t.Committed))
			if t.Validator != emptyString {
				req.Header.Set(headerIfRange, t.Validator)
			}
		}
		if policy.AfterBodyFailure && attempt == 0 {
			notify(Reconnecting)
		} else if !policy.AfterBodyFailure && t.Committed > 0 {
			notify(Resuming)
		}
		res, source, err := e.openAsset(req, policy)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// DoAsset has already spent the request's connection and retry budget.
			return err
		}
		closeResponse := func(cause error) error {
			closeErr := res.Body.Close()
			cancel()
			if closeErr != nil {
				return errors.Join(cause, closeErr)
			}
			return cause
		}
		if err = network.CheckStatus(res); err != nil {
			return closeResponse(err)
		}
		etag := res.Header.Get(headerETag)
		// Never append a partial response that contradicts the only validator.
		changed := t.Resource.SHA256 == "" && etag != "" && etag != t.Validator
		if t.Committed > 0 && (res.StatusCode == 200 || changed) {
			// A single-source HTTP client has no further routes to try.
			if t.Resource.SHA256 != "" || t.Validator != "" && res.Header.Get(headerETag) == t.Validator {
				return closeResponse(network.ErrNoRange)
			}
			if closeErr := closeResponse(nil); closeErr != nil {
				return closeErr
			}
			if closeErr := closeTemp(); closeErr != nil {
				return errors.Join(err, closeErr)
			}
			if err := e.reset(ctx, t); err != nil {
				return err
			}
			return e.transfer(ctx, t, progress, restarts+1, policy)
		}
		if t.Resource.Size < 0 {
			t.SizeInferred = true
		}
		if err = validateResponse(res, t); err != nil {
			if network.RelayName(source) != emptyString {
				t.Source = source
				t.OfficialOnly = true
			}
			return closeResponse(err)
		}
		if strings.HasPrefix(etag, doubleQuote) && !strings.HasPrefix(etag, weakETagPrefix) {
			t.Validator = etag
		}
		t.State = StateDownloading
		t.Source = source
		t.Error = emptyString
		if err = e.save(ctx, *t); err != nil {
			return closeResponse(err)
		}
		timer := time.AfterFunc(15*time.Second, cancel)
		err = e.copyBody(ctx, t, f, h, res, progress, timer)
		timer.Stop()
		err = closeResponse(err)
		if err == nil {
			return finish()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var bodyError *responseReadError
		if !errors.As(err, &bodyError) || attempt == 2 {
			return err
		}
		var status *network.StatusError
		if errors.As(err, &status) && !status.Retryable() {
			return err
		}
		policy.AfterBodyFailure = true
		notify(Reconnecting)
		policy.FailedSource = source
		policy.FailedRoute = network.AssetResponseRoute(res)
		if t.Validator == emptyString && t.Resource.SHA256 == emptyString {
			if closeErr := closeTemp(); closeErr != nil {
				return errors.Join(err, closeErr)
			}
			if err := e.reset(ctx, t); err != nil {
				return err
			}
			// Restart the file at byte zero but continue past the failed route.
			return e.transfer(ctx, t, progress, restarts+1, policy)
		}
		if err = f.Truncate(t.Committed); err != nil {
			return err
		}
		if _, err = f.Seek(t.Committed, io.SeekStart); err != nil {
			return err
		}
		h.Reset()
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err = io.CopyN(h, f, t.Committed); err != nil {
			return err
		}
	}
	return errors.New(errMsgDownloadAttemptsExhausted)
}

// The shared network service exposes source-aware asset requests. Plain HTTP
// clients remain usable by the engine for direct single-source transfers.
func (e *Engine) openAsset(req *http.Request, policy network.AssetPolicy) (*http.Response, string, error) {
	if client, ok := e.http.(interface {
		DoAsset(*http.Request, network.AssetPolicy) (*http.Response, string, error)
	}); ok {
		return client.DoAsset(req, policy)
	}
	res, err := e.http.Do(req)
	return res, sourceOfficial, err
}

type responseReadError struct{ error }

func (e *responseReadError) Unwrap() error { return e.error }

func validateResponse(res *http.Response, t *Task) error {
	if enc := res.Header.Get(headerContentEncoding); enc != emptyString && enc != identityEncoding {
		return errors.New(errMsgEncodedDownloadResponseRefused)
	}
	if res.StatusCode != 200 && res.StatusCode != 206 {
		return errors.New(errMsgUnexpectedDownloadStatus)
	}
	if res.StatusCode == 206 {
		var start, end, total int64
		if n, err := fmt.Sscanf(res.Header.Get(headerContentRange), contentRangeFormat, &start, &end, &total); err != nil || n != 3 || start != t.Committed || end < start || total <= end || end != total-1 {
			return errors.New(errMsgInvalidContentRange)
		}
		if t.Resource.Size >= 0 && t.Resource.Size != total {
			return errors.New(errMsgResourceLengthChanged)
		}
		t.Resource.Size = total
		if res.ContentLength >= 0 && res.ContentLength != end-start+1 {
			return errors.New(errMsgRangeResponseLengthMismatch)
		}
	} else if res.ContentLength >= 0 {
		if t.Resource.Size >= 0 && t.Resource.Size != res.ContentLength {
			return errors.New(errMsgResourceLengthMismatch)
		}
		t.Resource.Size = res.ContentLength
	}
	if t.Committed > 0 && t.Validator != emptyString && res.Header.Get(headerETag) != t.Validator && t.Resource.SHA256 == emptyString {
		return errors.New(errMsgResourceValidatorChanged)
	}
	return nil
}

func (e *Engine) checkpoint(ctx context.Context, t *Task, f *os.File, h hash.Hash, offset int64) error {
	if err := f.Sync(); err != nil {
		return err
	}
	next := *t
	next.Committed = offset
	next.PrefixSHA256 = hex.EncodeToString(h.Sum(nil))
	if err := e.save(ctx, next); err != nil {
		return err
	}
	*t = next
	return nil
}

func (e *Engine) copyBody(ctx context.Context, t *Task, f *os.File, h hash.Hash, res *http.Response, progress func(Task), idle *time.Timer) error {
	buffer := make([]byte, 128<<10)
	offset := t.Committed
	var budget int64
	last := time.Now()
	lastUI := time.Time{}
	sampleAt, sampleOffset := last, offset
	for {
		limit := e.bandwidth.current.Load()
		chunk := buffer
		if limit != nil {
			chunk = buffer[:limit.limiter.Burst()]
		}
		n, readErr := res.Body.Read(chunk)
		if n > 0 {
			// Charge actual bytes (a body read can be short). Time spent
			// waiting for local bandwidth is not an idle network connection.
			if limit != nil {
				idle.Stop()
				if err := limit.wait(ctx, n); err != nil {
					if saveErr := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset); saveErr != nil {
						return saveErr
					}
					return err
				}
			}
			idle.Reset(15 * time.Second)
			oversized := t.Resource.Size >= 0 && offset+int64(n) > t.Resource.Size
			if offset+int64(n) > 20<<30 || oversized {
				if oversized && network.RelayName(t.Source) != emptyString {
					t.OfficialOnly = true
				}
				return errors.New(errMsgDownloadExceedsExpectedSizeOr20GiBLimit)
			}
			if budget < int64(n) {
				remaining := max(int64(n), t.Resource.Size-offset)
				next, err := writeBudget(t.Path, remaining)
				if err != nil {
					return err
				}
				budget = next
			}
			budget -= int64(n)
			written, err := f.Write(buffer[:n])
			if err != nil {
				return err
			}
			if written != n {
				return io.ErrShortWrite
			}
			if _, err := h.Write(buffer[:n]); err != nil {
				return err
			}
			offset += int64(n)
			if time.Since(last) >= 2*time.Second {
				if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset); err != nil {
					return err
				}
				last = time.Now()
			}
			if progress != nil && time.Since(lastUI) >= 250*time.Millisecond {
				now := time.Now()
				snapshot := *t
				snapshot.Transferred = offset
				if elapsed := now.Sub(sampleAt); elapsed >= 250*time.Millisecond {
					snapshot.BytesPerSecond = int64(float64(offset-sampleOffset) / elapsed.Seconds())
					sampleAt, sampleOffset = now, offset
				}
				progress(snapshot)
				lastUI = now
			}
		}
		if readErr != nil {
			if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset); err != nil {
				return err
			}
			if readErr == io.EOF {
				if t.Resource.Size >= 0 && offset != t.Resource.Size {
					return &responseReadError{io.ErrUnexpectedEOF}
				}
				t.Resource.Size = offset
				return nil
			}
			return &responseReadError{readErr}
		}
		if ctx.Err() != nil {
			if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset); err != nil {
				return err
			}
			return ctx.Err()
		}
	}
}

func (e *Engine) verify(ctx context.Context, t *Task, f *os.File, progress func(Task)) error {
	t.State = StateVerifying
	var verified int64
	lastUI := time.Now()
	if progress != nil {
		progress(*t)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	buffer := make([]byte, 128<<10)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := f.Read(buffer)
		if n > 0 {
			if _, err := h.Write(buffer[:n]); err != nil {
				return err
			}
			verified += int64(n)
			if progress != nil && (verified == t.Resource.Size || time.Since(lastUI) >= 250*time.Millisecond) {
				snapshot := *t
				snapshot.VerifiedBytes = verified
				progress(snapshot)
				lastUI = time.Now()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	t.FinalSHA256 = hex.EncodeToString(h.Sum(nil))
	if t.Resource.SHA256 != emptyString && t.FinalSHA256 != t.Resource.SHA256 {
		return errors.New(errMsgSHA256Mismatch)
	}
	return f.Sync()
}

func (e *Engine) publish(ctx context.Context, t *Task) error {
	// Hard-link publication is atomic and cannot replace an existing destination.
	if err := os.Link(t.TempPath, t.Path); err != nil {
		matched, checkErr := matchesFile(ctx, *t, t.Path)
		if !matched {
			return errors.Join(fmt.Errorf(errMsgPublishWithoutOverwrite, err), checkErr)
		}
	}
	t.ResumeOnStartup = false
	t.State = StateCompleted
	if t.CompletedAt.IsZero() {
		t.CompletedAt = time.Now().UTC()
	}
	t.Error = emptyString
	if err := e.save(ctx, *t); err != nil {
		return err
	}
	if err := os.Remove(t.TempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Error = codeTemporaryCleanupFailed
		return e.save(ctx, *t)
	}
	return nil
}

// A previous publication left a temporary link. The final file may since
// have moved, or another file may have taken the temporary name.
func ownedTemp(t Task) bool {
	return t.ID != "" && filepath.Base(t.ID) == t.ID && t.Generation >= 1 && filepath.IsAbs(t.Path) && t.TempPath == tempPath(t) && !strings.EqualFold(t.Path, t.TempPath)
}

func cleanupPublishedTemp(ctx context.Context, t Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !ownedTemp(t) {
		return errors.New(errMsgUnconfirmedTemporaryFile)
	}
	tmp, err := os.Lstat(t.TempPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	final, err := os.Lstat(t.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !os.SameFile(tmp, final) {
		matched, err := matchesFile(ctx, t, t.TempPath)
		if err != nil {
			return err
		}
		if !matched {
			return errors.New(errMsgUnconfirmedTemporaryFile)
		}
	}
	if err := os.Remove(t.TempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func matchesFile(ctx context.Context, t Task, path string) (matched bool, returnErr error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() != t.Resource.Size || t.FinalSHA256 == emptyString {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			matched = false
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	h := sha256.New()
	buffer := make([]byte, 128<<10)
	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		n, err := f.Read(buffer)
		if n > 0 {
			if _, err := h.Write(buffer[:n]); err != nil {
				return false, err
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return false, err
		}
	}
	return hex.EncodeToString(h.Sum(nil)) == t.FinalSHA256, nil
}

// Cancel stops the task before removing its own current temporary file.
func (e *Engine) Cancel(ctx context.Context, id string) error {
	return e.cancelTask(ctx, id, nil)
}

// CancelSnapshot rejects a stale confirmation after a restart or phase change.
func (e *Engine) CancelSnapshot(ctx context.Context, shown Task) error {
	return e.cancelTask(ctx, shown.ID, &shown)
}

// RequiresCancelConfirmation is also true before the first progress event.
func (t Task) RequiresCancelConfirmation() bool {
	return max(t.Transferred, t.Committed) > 0 || t.State == StateDownloading || t.State == StateVerifying || t.State == StateFinalizing
}

var ErrCancelCleanup = errors.New("canceled task cleanup failed")

func (e *Engine) cancelTask(ctx context.Context, id string, shown *Task) error {
	e.mu.Lock()
	if shown != nil {
		current, ok := e.tasks[id]
		if r := e.running[id]; r != nil && r.live != nil {
			current = *r.live
		}
		if !ok || current.Generation != shown.Generation || current.State != shown.State || current.State == StateCanceled ||
			(!shown.RequiresCancelConfirmation() && current.RequiresCancelConfirmation()) {
			e.mu.Unlock()
			return nil
		}
	}
	if e.stopping[id] {
		e.mu.Unlock()
		return errors.New(errMsgTaskControllerIsStopping)
	}
	e.stopping[id] = true
	e.mu.Unlock()
	defer func() { e.mu.Lock(); delete(e.stopping, id); e.mu.Unlock() }()
	if err := e.Stop(id); err != nil {
		return err
	}
	e.mu.Lock()
	t, ok := e.tasks[id]
	e.mu.Unlock()
	if !ok {
		return errors.New(errMsgUnknownTask)
	}
	if t.State == StateCompleted {
		return errors.New(errMsgTaskIsCompleted)
	}
	if shown != nil && (t.Generation != shown.Generation || t.State == StateCanceled || (!shown.RequiresCancelConfirmation() && t.RequiresCancelConfirmation())) {
		return nil
	}
	t.ResumeOnStartup = false
	t.State = StateCanceled
	t.Error = emptyString
	if err := e.save(ctx, t); err != nil {
		return err
	}
	if err := cleanupCanceledTemp(t); err != nil {
		t.Error = codeTemporaryCleanupFailed
		return errors.Join(ErrCancelCleanup, err, e.save(ctx, t))
	}
	return nil
}

func cleanupCanceledTemp(t Task) error {
	if !ownedTemp(t) {
		return errors.New(errMsgUnconfirmedTemporaryFile)
	}
	info, err := os.Lstat(t.TempPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New(errMsgUnconfirmedTemporaryFile)
	}
	if err = os.Remove(t.TempPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
