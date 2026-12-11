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
	URL          string
	Size         int64
	SHA256       string
	AssetID      int64
	UpdatedAt    string
	DigestSource string
}
type Task struct {
	ID           string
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
}

type running struct {
	cancel context.CancelFunc
	done   chan struct{}
}
type Engine struct {
	mu       sync.Mutex
	db       *store.Store
	http     HTTPDoer
	tasks    map[string]Task
	running  map[string]running
	stopping map[string]bool
	closed   bool
}

func New(ctx context.Context, db *store.Store, http HTTPDoer) (*Engine, error) {
	e := &Engine{db: db, http: http, tasks: map[string]Task{}, running: map[string]running{}, stopping: map[string]bool{}}
	rows, err := db.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	for _, data := range rows {
		var t Task
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, err
		}
		if t.State != "Completed" && t.State != "Canceled" && t.State != "Failed" {
			if t.State != "Finalizing" {
				t.State = "Paused"
			}
		}
		e.tasks[t.ID] = t
	}
	return e, nil
}

func (e *Engine) Tasks() []Task {
	e.mu.Lock()
	defer e.mu.Unlock()
	var tasks []Task
	for _, t := range e.tasks {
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
	e.mu.Unlock()
	return nil
}

func (e *Engine) Enqueue(ctx context.Context, r Resource, path string) (Task, error) {
	if r.URL == "" || r.Size < -1 {
		return Task{}, errors.New("invalid resource")
	}
	if r.SHA256 != "" {
		b, err := hex.DecodeString(r.SHA256)
		if err != nil || len(b) != 32 {
			return Task{}, errors.New("invalid SHA-256")
		}
		r.SHA256 = strings.ToLower(r.SHA256)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return Task{}, err
	}
	if _, err := os.Lstat(absolute); err == nil {
		return Task{}, errors.New("destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Task{}, err
	}
	if _, err := os.Stat(filepath.Dir(absolute)); err != nil {
		return Task{}, err
	}
	id := rand.Text()
	t := Task{ID: id, Resource: r, Path: absolute, Generation: 1, State: "Queued", PrefixSHA256: emptyHash()}
	t.TempPath = tempPath(t)
	return t, e.save(ctx, t)
}

func tempPath(t Task) string {
	return filepath.Join(filepath.Dir(t.Path), ".github-downloader-"+t.ID+"-g"+strconv.Itoa(t.Generation)+".part")
}
func emptyHash() string { sum := sha256.Sum256(nil); return hex.EncodeToString(sum[:]) }

// Stop cancels a worker and waits until all writes and checkpoints have stopped.
func (e *Engine) Stop(id string) error {
	e.mu.Lock()
	r, ok := e.running[id]
	e.mu.Unlock()
	if ok {
		r.cancel()
		<-r.done
	}
	return nil
}
func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.closed = true
	var workers []running
	for _, r := range e.running {
		workers = append(workers, r)
		r.cancel()
	}
	e.mu.Unlock()
	for _, r := range workers {
		<-r.done
	}
}

func (e *Engine) Run(ctx context.Context, id string, progress func(Task)) error {
	e.mu.Lock()
	t, ok := e.tasks[id]
	if !ok {
		e.mu.Unlock()
		return errors.New("unknown task")
	}
	if e.closed || e.stopping[id] {
		e.mu.Unlock()
		return errors.New("task controller is stopping")
	}
	if len(e.running) >= 3 {
		e.mu.Unlock()
		return errors.New("three downloads are already active")
	}
	if _, ok := e.running[id]; ok {
		e.mu.Unlock()
		return errors.New("task already running")
	}
	if t.State == "Completed" || t.State == "Canceled" {
		e.mu.Unlock()
		return errors.New("task is finished")
	}
	ctx, cancel := context.WithCancel(ctx)
	worker := running{cancel: cancel, done: make(chan struct{})}
	e.running[id] = worker
	e.mu.Unlock()
	defer func() { cancel(); e.mu.Lock(); delete(e.running, id); close(worker.done); e.mu.Unlock() }()
	err := e.transfer(ctx, &t, progress, 0)
	if err != nil {
		if t.State == "Finalizing" || t.State == "Completed" {
			t.Error = err.Error()
		} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			t.State = "Paused"
			t.Error = ""
		} else if t.State != "Finalizing" && t.State != "Completed" {
			t.State = "Failed"
			t.Error = err.Error()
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
	t.Validator = ""
	t.FinalSHA256 = ""
	t.State = "Resolving"
	if err := e.save(ctx, *t); err != nil {
		return err
	}
	if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove previous temporary file: %w", err)
	}
	return nil
}

func (e *Engine) transfer(ctx context.Context, t *Task, progress func(Task), restarts int) error {
	if restarts >= 3 {
		return errors.New("resource restart limit reached")
	}
	if t.State == "Finalizing" {
		if _, err := os.Lstat(t.TempPath); err == nil && !matchesFile(ctx, *t, t.TempPath) {
			return errors.New("pending publication file failed verification")
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return e.publish(ctx, t)
	}
	if t.State == "Failed" && t.FinalSHA256 != "" && t.Resource.SHA256 != "" && t.FinalSHA256 != t.Resource.SHA256 {
		if err := e.reset(ctx, t); err != nil {
			return err
		}
	}
	// Prefix validation also reconstructs the incremental hash state.
	h := sha256.New()
	f, err := os.OpenFile(t.TempPath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return errors.New("temporary path is not a regular file")
	}
	if t.Committed > 0 {
		_, err = io.CopyN(h, f, t.Committed)
	}
	valid := err == nil && hex.EncodeToString(h.Sum(nil)) == t.PrefixSHA256 && (t.Committed == 0 || t.Validator != "" || t.Resource.SHA256 != "")
	if !valid {
		f.Close()
		if err := e.reset(ctx, t); err != nil {
			return err
		}
		return e.transfer(ctx, t, progress, restarts+1)
	}
	if err = f.Truncate(t.Committed); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Seek(t.Committed, io.SeekStart); err != nil {
		f.Close()
		return err
	}
	defer f.Close()
	if t.Resource.Size >= 0 && t.Committed == t.Resource.Size {
		return e.verify(ctx, t, f, progress)
	}
	bodyFailed := false
	failedSource := ""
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
		req.Header.Set("Accept-Encoding", "identity")
		if t.Committed > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", t.Committed))
			if t.Validator != "" {
				req.Header.Set("If-Range", t.Validator)
			}
		}
		res, source, err := e.openAsset(req, t.Resource.SHA256, bodyFailed, failedSource)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if attempt == 2 {
				return err
			}
			continue
		}
		if err = network.CheckStatus(res); err != nil {
			res.Body.Close()
			cancel()
			return err
		}
		if res.StatusCode == 200 && t.Committed > 0 {
			res.Body.Close()
			cancel()
			f.Close()
			if err := e.reset(ctx, t); err != nil {
				return err
			}
			return e.transfer(ctx, t, progress, restarts+1)
		}
		if err = validateResponse(res, t); err != nil {
			res.Body.Close()
			cancel()
			return err
		}
		etag := res.Header.Get("ETag")
		if strings.HasPrefix(etag, "\"") && !strings.HasPrefix(etag, "W/") {
			t.Validator = etag
		}
		t.State = "Downloading"
		t.Source = source
		t.Error = ""
		if err = e.save(ctx, *t); err != nil {
			res.Body.Close()
			cancel()
			return err
		}
		timer := time.AfterFunc(15*time.Second, cancel)
		err = e.copyBody(ctx, t, f, h, res, progress, timer)
		timer.Stop()
		res.Body.Close()
		cancel()
		if err == nil {
			return e.verify(ctx, t, f, progress)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var bodyError *responseReadError
		if errors.As(err, &bodyError) {
			bodyFailed = true
			failedSource = source
		}
		var status *network.StatusError
		if errors.As(err, &status) && !status.Retryable() {
			return err
		}
		if attempt == 2 {
			return err
		}
		if t.Validator == "" && t.Resource.SHA256 == "" {
			f.Close()
			if err := e.reset(ctx, t); err != nil {
				return err
			}
			return e.transfer(ctx, t, progress, restarts+1)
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
	return errors.New("download attempts exhausted")
}

// The shared network service exposes source-aware asset requests. Plain HTTP
// clients remain usable by the engine for direct single-source transfers.
func (e *Engine) openAsset(req *http.Request, digest string, bodyFailed bool, failedSource string) (*http.Response, string, error) {
	if client, ok := e.http.(interface {
		DoAsset(*http.Request, network.AssetPolicy) (*http.Response, string, error)
	}); ok {
		return client.DoAsset(req, network.AssetPolicy{SHA256: digest, AfterBodyFailure: bodyFailed, FailedSource: failedSource})
	}
	res, err := e.http.Do(req)
	return res, "official", err
}

type responseReadError struct{ error }

func (e *responseReadError) Unwrap() error { return e.error }

func validateResponse(res *http.Response, t *Task) error {
	if enc := res.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		return errors.New("encoded download response refused")
	}
	if res.StatusCode != 200 && res.StatusCode != 206 {
		return errors.New("unexpected download status")
	}
	if res.StatusCode == 206 {
		var start, end, total int64
		if n, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total); err != nil || n != 3 || start != t.Committed || end < start || total <= end || end != total-1 {
			return errors.New("invalid Content-Range")
		}
		if t.Resource.Size >= 0 && t.Resource.Size != total {
			return errors.New("resource length changed")
		}
		t.Resource.Size = total
		if res.ContentLength >= 0 && res.ContentLength != end-start+1 {
			return errors.New("range response length mismatch")
		}
	} else if res.ContentLength >= 0 {
		if t.Resource.Size >= 0 && t.Resource.Size != res.ContentLength {
			return errors.New("resource length mismatch")
		}
		t.Resource.Size = res.ContentLength
	}
	if t.Committed > 0 && t.Validator != "" && res.Header.Get("ETag") != t.Validator && t.Resource.SHA256 == "" {
		return errors.New("resource validator changed")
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
	last := time.Now()
	lastUI := time.Time{}
	for {
		n, readErr := res.Body.Read(buffer)
		if n > 0 {
			idle.Reset(15 * time.Second)
			if offset+int64(n) > 20<<30 || (t.Resource.Size >= 0 && offset+int64(n) > t.Resource.Size) {
				return errors.New("download exceeds expected size or 20 GiB limit")
			}
			written, err := f.Write(buffer[:n])
			if err != nil {
				return err
			}
			if written != n {
				return io.ErrShortWrite
			}
			h.Write(buffer[:n])
			offset += int64(n)
			if time.Since(last) >= 2*time.Second {
				if err := e.checkpoint(context.WithoutCancel(ctx), t, f, h, offset); err != nil {
					return err
				}
				last = time.Now()
			}
			if progress != nil && time.Since(lastUI) >= 250*time.Millisecond {
				snapshot := *t
				snapshot.Committed = offset
				progress(snapshot)
				lastUI = time.Now()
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
	t.State = "Verifying"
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
			h.Write(buffer[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	t.FinalSHA256 = hex.EncodeToString(h.Sum(nil))
	if t.Resource.SHA256 != "" && t.FinalSHA256 != t.Resource.SHA256 {
		return errors.New("SHA-256 mismatch")
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	t.State = "Finalizing"
	if err := e.save(ctx, *t); err != nil {
		return err
	}
	return e.publish(ctx, t)
}

func (e *Engine) publish(ctx context.Context, t *Task) error {
	// Hard-link publication is atomic and cannot replace an existing destination.
	if err := os.Link(t.TempPath, t.Path); err != nil {
		if !matchesFile(ctx, *t, t.Path) {
			return fmt.Errorf("publish without overwrite: %w", err)
		}
	}
	t.State = "Completed"
	t.Error = ""
	if err := e.save(ctx, *t); err != nil {
		return err
	}
	if err := os.Remove(t.TempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Error = "temporary_cleanup_failed"
		return e.save(ctx, *t)
	}
	return nil
}

func matchesFile(ctx context.Context, t Task, path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != t.Resource.Size || t.FinalSHA256 == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	buffer := make([]byte, 128<<10)
	for {
		if ctx.Err() != nil {
			return false
		}
		n, err := f.Read(buffer)
		if n > 0 {
			h.Write(buffer[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return false
		}
	}
	return hex.EncodeToString(h.Sum(nil)) == t.FinalSHA256
}

// Cancel stops the task before removing its own current temporary file.
func (e *Engine) Cancel(ctx context.Context, id string) error {
	e.mu.Lock()
	if e.stopping[id] {
		e.mu.Unlock()
		return errors.New("task controller is stopping")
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
		return errors.New("unknown task")
	}
	if t.State == "Completed" {
		return errors.New("task is completed")
	}
	t.State = "Canceled"
	if err := e.save(ctx, t); err != nil {
		return err
	}
	if err := os.Remove(t.TempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
