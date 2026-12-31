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
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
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
	// Used only before admission. Tasks keep their validated CatalogOrigin.
	MarketCommit string `json:"-"`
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
	Media                Publication `json:",omitzero"`
	CatalogOrigin        string      `json:",omitempty"`
	ExpectedSHA256       string      `json:",omitempty"`
	Origin               string      `json:",omitempty"`
	SubscriptionIntentID string      `json:",omitempty"`
	ID                   string
	CreatedAt            time.Time
	CompletedAt          time.Time
	Resource             Resource
	Path                 string
	TempPath             string
	Generation           int
	State                string
	Committed            int64
	PrefixSHA256         string
	// Empty for nonzero legacy checkpoints of unknown provenance. Never
	// infer ownership from the last response's validator or source.
	PrefixSource string              `json:",omitempty"`
	PrefixOrigin network.RelayOrigin `json:",omitzero"`
	RelayRound   network.RelayRound  `json:",omitzero"`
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
	// Saved with the checkpoint so Android can identify its writer after process death.
	GrantJob int `json:",omitempty"`
	// Live samples never change a durable checkpoint.
	Transferred    int64        `json:"-"`
	BytesPerSecond int64        `json:"-"`
	VerifiedBytes  int64        `json:"-"`
	Step           TransferStep `json:"-"`
}

type running struct {
	bound           *network.Service
	cancel          context.CancelCauseFunc
	done            chan struct{}
	ready           chan struct{}
	live            *Task
	publicRemaining int64
	emulated        bool
}

func (t Task) Verified() bool {
	r := t.Resource
	return t.State == StateCompleted && r.officialDigest() && r.SHA256 == t.FinalSHA256
}

type Engine struct {
	CheckCatalogTask func(context.Context, Task) error
	Files            LocalFiles // shared by queue admission, task actions and attachment views
	Media            MediaCall
	RouteLog         func(network.RouteEvent)
	enqueueMu        sync.Mutex // serialize automatic destination selection through task persistence
	mu               sync.Mutex
	maxActive        int
	bandwidth        bandwidth
	db               *store.Store
	http             HTTPDoer
	tasks            map[string]Task
	running          map[string]*running // includes pending admissions
	waiting          []string
	stopping         map[string]bool
	closed           bool
}

const (
	msgSkippedSnapshots = "Skipped invalid or mismatched download snapshots"
	fieldSnapshotCount  = "count"
)

func New(ctx context.Context, db *store.Store, http HTTPDoer) (*Engine, error) {
	e := &Engine{db: db, http: http, maxActive: maxActiveDownloads, tasks: map[string]Task{}, running: map[string]*running{}, stopping: map[string]bool{}}
	rows, err := db.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	skipped := emptyCount
	for _, row := range rows {
		var t Task
		// Validate before cleanup or any save. Never let a bad row write
		// another task's checkpoint or prevent independent tasks loading.
		if err := json.Unmarshal(row.Payload, &t); err != nil || t.ID == emptyString || t.ID != row.ID {
			skipped++
			continue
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
		if t.State != StateUnknown && t.State != StateCompleted && t.State != StateCanceled && t.State != StateFailed {
			if t.State != StateFinalizing {
				t.State = StatePaused
			}
		}
		e.tasks[t.ID] = t
	}
	if skipped != emptyCount {
		slog.Warn(msgSkippedSnapshots, fieldSnapshotCount, skipped)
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
	if len(e.running) != emptyCount {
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
	var err error
	switch t.State {
	case StateCompleted, StateCanceled, StateFailed:
		err = e.db.SaveTerminalTask(ctx, t.ID, t, store.DispatchState(strings.ToLower(t.State)))
	default:
		err = e.db.SaveTask(ctx, t.ID, t)
	}
	if err != nil {
		return err
	}
	e.publishTask(t)
	return nil
}

func (e *Engine) publishTask(t Task) {
	e.mu.Lock()
	e.tasks[t.ID] = t
	if r := e.running[t.ID]; r != nil {
		r.live = nil
	}
	e.mu.Unlock()
}

func (e *Engine) Enqueue(ctx context.Context, r Resource, path string) (Task, error) {
	return e.enqueue(ctx, r, path, false)
}

func (e *Engine) enqueue(ctx context.Context, r Resource, path string, desktop bool) (Task, error) {
	t, err := prepareTask(r, path, desktop)
	if err != nil {
		return Task{}, err
	}
	return t, e.save(ctx, t)
}

func prepareTask(r Resource, path string, desktop bool) (Task, error) {
	if r.URL == emptyString || r.Size < unknownSize {
		return Task{}, errors.New(errMsgInvalidResource)
	}
	if r.SHA256 != emptyString {
		b, err := hex.DecodeString(r.SHA256)
		if err != nil || len(b) != sha256.Size {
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
	t := Task{ID: id, ResumeOnStartup: desktop, CreatedAt: time.Now().UTC(), Resource: r, Path: absolute, Generation: initialGeneration, State: StateQueued, PrefixSHA256: emptyHash()}
	t.TempPath = tempPath(t)
	return t, nil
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
	if n != firstIndex {
		n = min(maxActiveDownloads, max(minActiveDownloads, n))
	}
	e.maxActive = n
	e.admitLocked()
}

// A waiting caller owns its goroutine and context; the engine only grants
// slots. Dequeuing reserves the slot before the caller can start its transfer.
func (e *Engine) admitLocked() {
	for !e.closed && len(e.waiting) > emptyCount && (e.maxActive == unlimitedDownloads || len(e.running)-len(e.waiting) < e.maxActive) {
		id := e.waiting[firstIndex]
		if e.running[id].bound != nil && !e.volumeReady(id) {
			return
		}
		e.waiting[firstIndex] = emptyString
		e.waiting = e.waiting[secondIndex:]
		close(e.running[id].ready)
	}
}

func (t Task) publishedFile() store.PublishedTask {
	return store.PublishedTask{ID: t.ID, Path: t.Path, TargetOS: t.Media.TargetOS, TargetArch: t.Media.TargetArch, TargetVariant: t.Media.TargetVariant, ContentURI: t.Media.URI, DisplayName: t.Media.Name, Size: t.Resource.Size, OriginalName: t.Media.OriginalName, OriginalURL: t.Resource.URL, CompletedAt: t.CompletedAt, FinalSHA256: t.FinalSHA256,
		RepositoryID: t.Resource.RepositoryID, ReleaseID: t.Resource.ReleaseID, AssetID: t.Resource.AssetID}
}

// ClearCompleted forgets indexed task snapshots. It never deletes user files.
func (e *Engine) ClearCompleted(ctx context.Context) error {
	completed := slices.DeleteFunc(e.Tasks(), func(t Task) bool { return t.State != StateCompleted })
	_, err := e.ClearRecords(ctx, completed)
	return err
}

func (t Task) CanClearRecord() bool {
	return !t.Media.Cleanup && (t.State == StateCompleted || t.State == StateFailed || t.State == StateCanceled)
}

// ClearRecords reserves idle snapshots before touching their temporary files.
// A concurrent retry or a changed checkpoint invalidates the user's selection.
func (e *Engine) ClearRecords(ctx context.Context, shown []Task) (int, error) {
	e.mu.Lock()
	var selected []Task
	for _, snapshot := range shown {
		t, ok := e.tasks[snapshot.ID]
		if !ok || !t.CanClearRecord() || e.running[t.ID] != nil || e.stopping[t.ID] ||
			t.State != snapshot.State || t.Generation != snapshot.Generation ||
			t.Committed != snapshot.Committed || t.PrefixSHA256 != snapshot.PrefixSHA256 {
			continue
		}
		e.stopping[t.ID] = true
		selected = append(selected, t)
	}
	e.mu.Unlock()

	var published []store.PublishedTask
	var canceled []string
	var cleanupErr error
	for _, task := range selected {
		if ctx.Err() != nil {
			break
		}
		var err error
		switch task.State {
		case StateCompleted:
			if task.Error == codeTemporaryCleanupFailed {
				err = cleanupPublishedTemp(ctx, task)
			}
		case StateFailed:
			err = e.cancelIdle(ctx, task)
		case StateCanceled:
			if task.Error == codeTemporaryCleanupFailed {
				err = cleanupCanceledTemp(task)
			}
		}
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		} else if task.State == StateCompleted {
			published = append(published, task.publishedFile())
		} else {
			canceled = append(canceled, task.ID)
		}
	}
	removed, err := e.db.ClearTaskRecords(ctx, published, canceled)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, task := range selected {
		delete(e.stopping, task.ID)
	}
	if err != nil {
		return emptyCount, errors.Join(cleanupErr, err)
	}
	for _, id := range removed {
		delete(e.tasks, id)
	}
	return len(removed), errors.Join(cleanupErr, ctx.Err())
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
	return e.prepareRun(ctx, id, progress, false, false, nil, noGrant)()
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
	return e.prepareQueued(ctx, id, progress, false, nil, noGrant)
}

// PrepareRestartQueued discards a retained prefix only on explicit request.
func (e *Engine) PrepareRestartQueued(ctx context.Context, id string, progress func(Task)) func() error {
	return e.prepareQueued(ctx, id, progress, true, nil, noGrant)
}

const noGrant = 0

// PrepareAuthorized queues a system-authorized transfer on its assigned
// network. The owner must call the returned function even after revocation.
func (e *Engine) PrepareAuthorized(ctx context.Context, id string, bound *network.Service, job int, restart bool, progress func(Task)) func() error {
	if bound == nil || job <= noGrant {
		return func() error { return context.Canceled }
	}
	return e.prepareQueued(ctx, id, progress, restart, bound, job)
}

func (e *Engine) prepareQueued(ctx context.Context, id string, progress func(Task), restart bool, bound *network.Service, job int) func() error {
	return e.prepareRun(ctx, id, func(snapshot Task) {
		e.mu.Lock()
		e.running[id].live = &snapshot
		e.mu.Unlock()
		if progress != nil {
			progress(snapshot)
		}
	}, true, restart, bound, job)
}

func (e *Engine) prepareRun(ctx context.Context, id string, progress func(Task), queue, restart bool, bound *network.Service, job int) func() error {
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
	if t.State == StateCompleted || t.State == StateCanceled || t.State == StateUnknown {
		return func() error { return errors.New(errMsgTaskIsFinished) }
	}
	// Queue admission clears the original failure. Only the same job can
	// carry an unconsumed restart across a network interruption.
	restart = restart && (t.State == StateFailed && t.Error == network.ErrNoRange.Error() ||
		job != noGrant && job == t.GrantJob && t.State == StatePaused)
	if job != noGrant && job != t.GrantJob {
		t.RelayRound = t.RelayRound.NextRound()
	}
	t.GrantJob = job
	if !queue && e.maxActive != unlimitedDownloads && len(e.running) >= e.maxActive {
		return func() error { return ErrCapacity }
	}
	ctx, cancel := context.WithCancelCause(ctx)
	worker := &running{bound: bound, cancel: cancel, done: make(chan struct{}), ready: make(chan struct{})}
	e.running[id] = worker
	e.waiting = append(e.waiting, id)
	e.admitLocked()
	waiting := len(e.waiting) > emptyCount
	return func() error { return e.run(ctx, t, worker, progress, queue, waiting, restart) }
}

func (e *Engine) run(ctx context.Context, t Task, worker *running, progress func(Task), queue, waiting, restart bool) error {
	id := t.ID
	defer func() {
		worker.cancel(nil)
		e.mu.Lock()
		if i := slices.Index(e.waiting, id); i >= firstIndex {
			e.waiting = slices.Delete(e.waiting, i, i+indexStep)
		}
		delete(e.running, id)
		close(worker.done)
		e.admitLocked()
		e.mu.Unlock()
	}()
	desktop := queue && worker.bound == nil
	manualRetry := desktop && t.State == StateFailed
	if worker.bound == nil && (restart || t.State == StateFailed || !t.ResumeOnStartup) {
		t.RelayRound = t.RelayRound.NextRound()
	}
	if retry := t.State == StateFailed; retry || desktop && !t.ResumeOnStartup {
		t.ResumeOnStartup = desktop
		if !queue {
			t.State = StateResolving
		} else if t.State != StateFinalizing {
			t.State = StateQueued
		}
		t.Error = emptyString
		save := e.db.SaveTask
		if retry {
			save = e.db.SaveRetriedTask
		}
		if err := save(context.WithoutCancel(ctx), id, t); err != nil {
			return err
		}
		e.publishTask(t)
	}
	if waiting {
		snapshot := t
		snapshot.State = StateQueued
		snapshot.Error = emptyString
		if progress != nil {
			progress(snapshot)
		}
		select {
		case <-worker.ready:
		case <-ctx.Done():
		}
	}
	err := ctx.Err()
	// Queueing can outlive a catalog refresh. Validate after obtaining the
	// slot and before discarding a prefix or starting a network request.
	if err == nil && desktop && t.State != StateFinalizing && t.CatalogOrigin != emptyString && e.CheckCatalogTask != nil {
		err = e.CheckCatalogTask(ctx, t)
	}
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
		transport := e.http
		if worker.bound != nil {
			transport = worker.bound
		}
		var order network.AssetOrder
		if client, ok := transport.(interface{ AssetOrder() network.AssetOrder }); ok {
			order = client.AssetOrder()
		}
		policy := network.AssetPolicy{TaskID: t.ID, Round: &t.RelayRound, SHA256: t.Resource.SHA256, Order: order, ManualRetry: manualRetry}
		policy.SaveRound = func(next network.RelayRound) error {
			snapshot := t
			snapshot.RelayRound = next
			return e.save(ctx, snapshot)
		}
		if client, ok := transport.(interface{ RelayOrder() []string }); ok {
			policy.RelayOrder = client.RelayOrder()
		}
		ctx = network.WithRouteLog(ctx, t.ID, e.RouteLog)
		ctx = network.WithRouteStage(ctx, network.DownloadRequest)
		err = e.transfer(ctx, &t, progress, noRestarts, policy, transport)
		// Android may report loss of the assigned network just after the
		// socket fails. Let revocation cancel this writer before saving a
		// terminal failure. Never retry on the old path or delay local errors.
		if t.GrantJob != noGrant && err != nil && !errors.Is(err, network.ErrBinding) {
			switch taskReason(err) {
			case ReasonNetwork, ReasonDNS:
				select {
				case <-ctx.Done():
					err = ctx.Err()
				case <-time.After(networkChangeGrace):
				}
			}
		}
		network.RouteResult(ctx, network.DownloadDone, err)
	}
	if err != nil {
		t.ResumeOnStartup = desktop && errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled) && context.Cause(ctx) != errManualPause
		if t.State == StateCompleted && e.Media != nil {
			// History was committed. Pending cleanup remains durable for the next open.
			return err
		}
		if t.State == StateFinalizing || t.State == StateCompleted {
			t.Error = taskReason(err)
			if e.Media != nil {
				switch {
				case t.Media.Review:
					t.Error = mediaUnclear
				case errors.Is(err, ErrPrivateCopy):
					t.Error = ReasonPrivateCopy
				case errors.Is(err, syscall.ENOSPC), errors.Is(err, ErrDiskSpace):
					t.Error = ReasonSpace
				case errors.Is(err, context.Canceled):
					t.Error = emptyString
				default:
					t.Error = ReasonFile
				}
			}
		} else if (t.GrantJob != noGrant && errors.Is(err, network.ErrBinding)) || (ctx.Err() != nil && errors.Is(err, ctx.Err())) {
			// Losing a bound socket suspends this grant until Android supplies a new path.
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
	t.Committed = emptyBytes
	t.PrefixSource = emptyString
	t.PrefixOrigin = network.RelayOrigin{}
	t.PrefixSHA256 = emptyHash()
	t.Validator = emptyString
	t.FinalSHA256 = emptyString
	// Older web tasks predate SizeInferred. The HTML provider never supplies
	// a length, so a stored relay length is not release metadata either.
	if t.SizeInferred || (t.Resource.DigestSource == sourceOfficialWeb && network.IsRelay(t.Source)) {
		t.Resource.Size = unknownSize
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

func (e *Engine) transfer(ctx context.Context, t *Task, progress func(Task), restarts int, policy network.AssetPolicy, transport HTTPDoer) (returnErr error) {
	if restarts >= maxRestarts {
		return errors.New(errMsgResourceRestartLimitReached)
	}
	if t.State == StateFinalizing {
		if e.Media != nil {
			return e.saveMedia(ctx, t, progress)
		}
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
	rejectedRelay := t.OfficialOnly && t.Source != emptyString && t.Source != sourceOfficial
	if rejectedRelay || (t.FinalSHA256 != emptyString && !t.acceptsDigest()) {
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
	f, err := os.OpenFile(t.TempPath, os.O_RDWR|os.O_CREATE, privateFileMode)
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
	if t.Committed > emptyBytes {
		notify(CheckingPrefix)
		err = hashPrefix(ctx, h, f, t.Committed)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
	}
	valid := err == nil && hex.EncodeToString(h.Sum(nil)) == t.PrefixSHA256 && (t.Committed == emptyBytes || t.Validator != emptyString || t.Resource.SHA256 != emptyString)
	if !valid {
		if closeErr := closeTemp(); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		if err := e.reset(ctx, t); err != nil {
			return err
		}
		return e.transfer(ctx, t, progress, restarts+restartStep, policy, transport)
	}
	if err = f.Truncate(t.Committed); err != nil {
		return err
	}
	if _, err = f.Seek(t.Committed, io.SeekStart); err != nil {
		return err
	}
	finish := func(res *http.Response) error {
		verifyErr := e.verify(ctx, t, f, progress)
		singleRelay := t.Committed > emptyBytes && network.IsRelay(t.PrefixSource)
		if verifyErr == nil && res != nil && singleRelay && t.PrefixSource == t.Source {
			network.FinishAsset(res, network.RelayVerified)
		}
		if t.FinalSHA256 != emptyString && t.Resource.officialDigest() && t.FinalSHA256 != t.Resource.SHA256 {
			t.OfficialOnly = true
			if singleRelay {
				switch {
				case confirmsRelayErrorPage(f):
					if res != nil && t.PrefixSource == t.Source {
						network.FinishAsset(res, network.RelayErrorPage)
					}
				case res != nil && t.PrefixSource == t.Source:
					network.FinishAsset(res, network.RelayDigestMismatch)
				default:
					if client, ok := transport.(interface {
						RejectRelayPrefix(string, network.RelayOrigin)
					}); ok {
						client.RejectRelayPrefix(t.PrefixSource, t.PrefixOrigin)
					}
				}
			}
		}
		if verifyErr != nil {
			return verifyErr
		}
		if err := closeTemp(); err != nil {
			return err
		}
		t.State = StateFinalizing
		if err := e.save(ctx, *t); err != nil {
			return err
		}
		if e.Media != nil {
			return e.saveMedia(ctx, t, progress)
		}
		return e.publish(ctx, t)
	}
	if t.Resource.Size >= emptyBytes && t.Committed == t.Resource.Size {
		return finish(nil)
	}
	// Local publication may have reset a corrupt checkpoint. Only a fresh
	// Android grant can download the replacement, never the default client.
	if e.Media != nil && t.GrantJob == noGrant {
		return ErrPrivateCopy
	}
	policy.OfficialOnly = t.OfficialOnly || !t.Resource.officialDigest()
	policy.OnSwitch = func() { notify(SwitchingRoute) }
	for attempt := firstIndex; attempt < transferAttempts; attempt++ {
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
		if t.Committed > emptyBytes {
			req.Header.Set(headerRange, fmt.Sprintf(rangeFormat, t.Committed))
			if t.Validator != emptyString {
				req.Header.Set(headerIfRange, t.Validator)
			}
		}
		if policy.AfterBodyFailure && attempt == firstIndex {
			notify(Reconnecting)
		} else if !policy.AfterBodyFailure && t.Committed > emptyBytes {
			notify(Resuming)
		}
		policy.ValidatorSource = network.RouteRelayID(t.Source)
		policy.Size, policy.Offset = t.Resource.Size, t.Committed
		if t.SizeInferred {
			policy.Size = unknownSize
		}
		res, source, err := openAsset(transport, req, policy)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// DoAsset has already spent the request's connection and retry budget.
			return err
		}
		// Every exit settles the attempt. Transport slots are released
		// separately so hashing never holds an HTTP reservation.
		defer network.FinishAsset(res, network.RelayNeutral)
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
		changed := t.Resource.SHA256 == emptyString && etag != emptyString && etag != t.Validator
		if t.Committed > emptyBytes && (res.StatusCode == http.StatusOK || changed) {
			// A single-source HTTP client has no further routes to try.
			if t.Resource.SHA256 != emptyString || t.Validator != emptyString && res.Header.Get(headerETag) == t.Validator {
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
			return e.transfer(ctx, t, progress, restarts+restartStep, policy, transport)
		}
		if t.Resource.Size < emptyBytes {
			t.SizeInferred = true
		}
		if err = validateResponse(res, t); err != nil {
			if network.IsRelay(source) {
				outcome := network.RelayBadLength
				if errors.Is(err, errInvalidContentRange) {
					outcome = network.RelayBadRange
				}
				network.FinishAsset(res, outcome)
				t.Source = network.StoredRelayID(source)
				t.OfficialOnly = true
			}
			return closeResponse(err)
		}
		if source != network.RouteRelayID(t.Source) {
			t.Validator = emptyString
		}
		if strings.HasPrefix(etag, doubleQuote) && !strings.HasPrefix(etag, weakETagPrefix) {
			t.Validator = etag
		}
		t.State = StateDownloading
		t.Source = network.StoredRelayID(source)
		t.Error = emptyString
		if err = e.save(ctx, *t); err != nil {
			return closeResponse(err)
		}
		timer := time.AfterFunc(idleSeconds*time.Second, cancel)
		err = e.copyBody(ctx, t, f, h, res, progress, timer)
		timer.Stop()
		err = closeResponse(err)
		if err == nil {
			return finish(res)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var bodyError *responseReadError
		if errors.As(err, &bodyError) {
			network.FinishAsset(res, network.RelayInterrupted)
		} else if t.OfficialOnly && network.IsRelay(t.Source) {
			network.FinishAsset(res, network.RelayBadLength)
		}
		if bodyError == nil || attempt == lastTransferAttempt {
			return err
		}
		var status *network.StatusError
		if errors.As(err, &status) && !status.Retryable() {
			return err
		}
		network.RouteBodyFailure(ctx, err)
		policy.BodyFailed(res, source)
		notify(Reconnecting)
		if t.Validator == emptyString && t.Resource.SHA256 == emptyString {
			if closeErr := closeTemp(); closeErr != nil {
				return errors.Join(err, closeErr)
			}
			if err := e.reset(ctx, t); err != nil {
				return err
			}
			// Restart the file at byte zero but continue past the failed route.
			return e.transfer(ctx, t, progress, restarts+restartStep, policy, transport)
		}
		if err = f.Truncate(t.Committed); err != nil {
			return err
		}
		if _, err = f.Seek(t.Committed, io.SeekStart); err != nil {
			return err
		}
		h.Reset()
		if _, err = f.Seek(fileStart, io.SeekStart); err != nil {
			return err
		}
		if err = hashPrefix(ctx, h, f, t.Committed); err != nil {
			return err
		}
	}
	return errors.New(errMsgDownloadAttemptsExhausted)
}

// The shared network service exposes source-aware asset requests. Plain HTTP
// clients remain usable by the engine for direct single-source transfers.
func openAsset(transport HTTPDoer, req *http.Request, policy network.AssetPolicy) (*http.Response, string, error) {
	if client, ok := transport.(interface {
		DoAsset(*http.Request, network.AssetPolicy) (*http.Response, string, error)
	}); ok {
		return client.DoAsset(req, policy)
	}
	res, err := transport.Do(req)
	return res, sourceOfficial, err
}

type responseReadError struct{ error }

func (e *responseReadError) Unwrap() error { return e.error }

var errInvalidContentRange = errors.New(errMsgInvalidContentRange)

func validateResponse(res *http.Response, t *Task) error {
	if enc := res.Header.Get(headerContentEncoding); enc != emptyString && enc != identityEncoding {
		return errors.New(errMsgEncodedDownloadResponseRefused)
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		return errors.New(errMsgUnexpectedDownloadStatus)
	}
	if res.StatusCode == http.StatusPartialContent {
		var start, end, total int64
		if n, err := fmt.Sscanf(res.Header.Get(headerContentRange), contentRangeFormat, &start, &end, &total); err != nil || n != contentRangeFields || start != t.Committed || end < start || total <= end || end != total-lastIndexOffset {
			return errInvalidContentRange
		}
		if t.Resource.Size >= emptyBytes && t.Resource.Size != total {
			return errors.New(errMsgResourceLengthChanged)
		}
		t.Resource.Size = total
		if res.ContentLength >= emptyBytes && res.ContentLength != end-start+indexStep {
			return errors.New(errMsgRangeResponseLengthMismatch)
		}
	} else if res.ContentLength >= emptyBytes {
		if t.Resource.Size >= emptyBytes && t.Resource.Size != res.ContentLength {
			return errors.New(errMsgResourceLengthMismatch)
		}
		t.Resource.Size = res.ContentLength
	}
	if t.Committed > emptyBytes && t.Validator != emptyString && res.Header.Get(headerETag) != t.Validator && t.Resource.SHA256 == emptyString {
		return errors.New(errMsgResourceValidatorChanged)
	}
	return nil
}

const mixedPrefixSource = "mixed"

func (e *Engine) checkpoint(ctx context.Context, t *Task, f *os.File, h hash.Hash, offset int64, res *http.Response) error {
	if err := f.Sync(); err != nil {
		return err
	}
	next := *t
	if offset > t.Committed {
		switch {
		case t.Committed == emptyBytes:
			next.PrefixSource = t.Source
			next.PrefixOrigin = network.AssetOrigin(res)
		case t.PrefixSource != emptyString && t.PrefixSource != t.Source:
			next.PrefixSource = mixedPrefixSource
			next.PrefixOrigin = network.RelayOrigin{}
		}
	}
	next.Committed = offset
	next.PrefixSHA256 = hex.EncodeToString(h.Sum(nil))
	if err := e.save(ctx, next); err != nil {
		return err
	}
	*t = next
	return nil
}

func (e *Engine) copyBody(ctx context.Context, t *Task, f *os.File, h hash.Hash, res *http.Response, progress func(Task), idle *time.Timer) error {
	buffer := make([]byte, transferBufferKiB<<kibShift)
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
		if ctx.Err() != nil {
			if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset, res); err != nil {
				return err
			}
			return ctx.Err()
		}
		if n > firstIndex {
			// Charge actual bytes (a body read can be short). Time spent
			// waiting for local bandwidth is not an idle network connection.
			if limit != nil {
				network.AssetLimited(res)
				idle.Stop()
				if err := limit.wait(ctx, n); err != nil {
					if saveErr := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset, res); saveErr != nil {
						return saveErr
					}
					return err
				}
			}
			idle.Reset(idleSeconds * time.Second)
			oversized := t.Resource.Size >= emptyBytes && offset+int64(n) > t.Resource.Size
			if offset+int64(n) > maxAssetGiB<<gibShift || oversized {
				if oversized && network.IsRelay(t.Source) {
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
			if readErr == nil && time.Since(last) >= checkpointSeconds*time.Second {
				if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset, res); err != nil {
					return err
				}
				last = time.Now()
			}
			if progress != nil && time.Since(lastUI) >= progressMillis*time.Millisecond {
				now := time.Now()
				snapshot := *t
				snapshot.Transferred = offset
				if elapsed := now.Sub(sampleAt); elapsed >= progressMillis*time.Millisecond {
					snapshot.BytesPerSecond = int64(float64(offset-sampleOffset) / elapsed.Seconds())
					sampleAt, sampleOffset = now, offset
				}
				progress(snapshot)
				lastUI = now
			}
		}
		if readErr != nil {
			// A 200 starts at byte zero. Commit its rejection with the EOF
			// checkpoint so recovery cannot append a Range to a gateway page.
			short := readErr == io.EOF && t.Resource.Size >= emptyBytes && offset != t.Resource.Size
			errorPage := short && res.StatusCode == http.StatusOK && network.IsRelay(t.Source) && confirmsRelayErrorPage(f)
			if errorPage {
				t.OfficialOnly = true
				network.FinishAsset(res, network.RelayErrorPage)
			}
			if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset, res); err != nil {
				return err
			}
			if errorPage {
				return errors.New(errMsgResourceLengthMismatch)
			}
			if readErr == io.EOF {
				if short {
					return &responseReadError{io.ErrUnexpectedEOF}
				}
				t.Resource.Size = offset
				return nil
			}
			return &responseReadError{readErr}
		}
		if ctx.Err() != nil {
			if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset, res); err != nil {
				return err
			}
			return ctx.Err()
		}
	}
}

// A pause must not wait for the entire committed prefix to be read.
func hashPrefix(ctx context.Context, h hash.Hash, r io.Reader, remaining int64) error {
	buf := make([]byte, transferBufferKiB<<kibShift)
	for remaining > emptyBytes {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(r, buf[:min(remaining, int64(len(buf)))])
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return io.EOF
		}
		if err != nil {
			return err
		}
		if _, err = h.Write(buf[:n]); err != nil {
			return err
		}
		remaining -= int64(n)
	}
	return ctx.Err()
}

func (e *Engine) verify(ctx context.Context, t *Task, f *os.File, progress func(Task)) error {
	t.State = StateVerifying
	var verified int64
	lastUI := time.Now()
	if progress != nil {
		progress(*t)
	}
	if _, err := f.Seek(fileStart, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	buffer := make([]byte, transferBufferKiB<<kibShift)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := f.Read(buffer)
		if n > firstIndex {
			if _, err := h.Write(buffer[:n]); err != nil {
				return err
			}
			verified += int64(n)
			if progress != nil && (verified == t.Resource.Size || time.Since(lastUI) >= progressMillis*time.Millisecond) {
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
	if !t.acceptsDigest() {
		return errors.New(errMsgSHA256Mismatch)
	}
	return f.Sync()
}

func (t Task) acceptsDigest() bool {
	return (t.Resource.SHA256 == emptyString || t.Resource.SHA256 == t.FinalSHA256) && (t.ExpectedSHA256 == emptyString || strings.EqualFold(t.ExpectedSHA256, t.FinalSHA256))
}
func (t Task) CatalogVerified() bool {
	return t.State == StateCompleted && t.ExpectedSHA256 != emptyString && t.acceptsDigest()
}
func (e *Engine) publish(ctx context.Context, t *Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !t.acceptsDigest() {
		return errors.New(errMsgSHA256Mismatch)
	}
	// Publish atomically without replacing an existing destination.
	if err := publishExclusive(t.TempPath, t.Path); err != nil {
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
	return t.ID != emptyString && filepath.Base(t.ID) == t.ID && t.Generation >= initialGeneration && filepath.IsAbs(t.Path) && t.TempPath == tempPath(t) && !strings.EqualFold(t.Path, t.TempPath)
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
	sum, err := fileDigest(ctx, f)
	return err == nil && sum == t.FinalSHA256, err
}

func fileDigest(ctx context.Context, f *os.File) (string, error) {
	h := sha256.New()
	buffer := make([]byte, transferBufferKiB<<kibShift)
	for {
		if ctx.Err() != nil {
			return emptyString, ctx.Err()
		}
		n, err := f.Read(buffer)
		if n > firstIndex {
			if _, err := h.Write(buffer[:n]); err != nil {
				return emptyString, err
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return emptyString, err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Cancel stops the task before removing its own current temporary file.
func (e *Engine) Cancel(ctx context.Context, id string) error {
	return e.cancelTask(ctx, id, nil, false)
}

// CancelSnapshot rejects a stale confirmation after a restart or phase change.
func (e *Engine) CancelSnapshot(ctx context.Context, shown Task) error {
	return e.cancelTask(ctx, shown.ID, &shown, false)
}

// RequiresCancelConfirmation is also true before the first progress event.
func (t Task) RequiresCancelConfirmation() bool {
	return max(t.Transferred, t.Committed) > emptyBytes || t.State == StateDownloading || t.State == StateVerifying || t.State == StateFinalizing
}

var ErrCancelCleanup = errors.New(errMsgCanceledCleanup)

// InProgress includes a queued task that has not yet acquired a worker.
func (t Task) InProgress() bool {
	switch t.State {
	case StateQueued, StateResolving, StateDownloading, StateVerifying, StateFinalizing:
		return true
	}
	return false
}

// CancelTransfer follows phase changes within one active generation. A new
// generation or a completed download never belongs to the old progress button.
func (e *Engine) CancelTransfer(ctx context.Context, shown Task) error {
	if !shown.InProgress() {
		return nil
	}
	return e.cancelTask(ctx, shown.ID, &shown, true)
}

func (e *Engine) cancelTask(ctx context.Context, id string, shown *Task, transfer bool) error {
	e.mu.Lock()
	if shown != nil {
		current, ok := e.tasks[id]
		if r := e.running[id]; r != nil && r.live != nil {
			current = *r.live
		}
		valid := current.State == shown.State && current.State != StateCanceled &&
			(shown.RequiresCancelConfirmation() || !current.RequiresCancelConfirmation())
		if transfer {
			valid = current.InProgress()
		}
		if !ok || current.Generation != shown.Generation || !valid {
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
	if t.State == StateUnknown || t.Media.Intent || t.Media.Review {
		return ErrPublishing
	}
	if t.State == StateCompleted {
		return errors.New(errMsgTaskIsCompleted)
	}
	if shown != nil && (t.Generation != shown.Generation || t.State == StateCanceled || !transfer && !shown.RequiresCancelConfirmation() && t.RequiresCancelConfirmation()) {
		return nil
	}
	return e.cancelIdle(ctx, t)
}

func (e *Engine) cancelIdle(ctx context.Context, t Task) error {
	if e.Media != nil && t.State == StateFinalizing && ownedTemp(t) {
		if err := stageLegacy(ctx, t); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if e.Media != nil && t.Media.Token != emptyString {
		if err := e.inspectMedia(ctx, &t); err != nil {
			return err
		}
		if t.State == StateCompleted {
			return ErrPublishing
		}
		t.Media.Cleanup = true
	}
	t.ResumeOnStartup = false
	t.State = StateCanceled
	t.Error = emptyString
	if err := e.save(ctx, t); err != nil {
		return err
	}
	if t.Media.Cleanup {
		return e.cleanMedia(&t)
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

const (
	networkChangeGrace    = 500 * time.Millisecond
	checkpointSeconds     = 2
	contentRangeFields    = 3
	errMsgCanceledCleanup = "canceled task cleanup failed"
	fileStart             = 0
	idleSeconds           = 15
	initialGeneration     = 1
	lastTransferAttempt   = transferAttempts - lastIndexOffset
	maxActiveDownloads    = 3
	maxAssetGiB           = 20
	maxRestarts           = 3
	minActiveDownloads    = 2
	noRestarts            = 0
	progressMillis        = 250
	restartStep           = 1
	sha256HexLength       = 64
	transferAttempts      = 3
	unknownSize           = -1
	unlimitedDownloads    = 0
)
