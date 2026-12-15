package downloader

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// EnqueueIn uses a single untrusted filename under the user's chosen directory.
// Pending tasks reserve names even before publication creates the final file.
func (e *Engine) EnqueueIn(ctx context.Context, r Resource, dir, name string) (Task, error) {
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	return e.enqueueIn(ctx, r, dir, name, reservedPaths(e.Tasks()))
}

// Selection binds the suggested filename to the exact release asset.
type Selection struct {
	Resource Resource
	Name     string
}

// SameAsset rejects republished assets even if the original URL is reused.
func (r Resource) SameAsset(other Resource) bool {
	if r.RepositoryID != 0 && other.RepositoryID != 0 && r.RepositoryID != other.RepositoryID ||
		r.Owner != "" && other.Owner != "" && !strings.EqualFold(r.Owner, other.Owner) ||
		r.Repo != "" && other.Repo != "" && !strings.EqualFold(r.Repo, other.Repo) ||
		r.Tag != "" && other.Tag != "" && r.Tag != other.Tag ||
		r.ReleaseID != 0 && other.ReleaseID != 0 && r.ReleaseID != other.ReleaseID ||
		r.Size >= 0 && other.Size >= 0 && r.Size != other.Size ||
		r.UpdatedAt != "" && other.UpdatedAt != "" && r.UpdatedAt != other.UpdatedAt ||
		r.SHA256 != "" && other.SHA256 != "" && !strings.EqualFold(r.SHA256, other.SHA256) {
		return false
	}
	if r.AssetID != 0 && other.AssetID != 0 {
		return r.AssetID == other.AssetID
	}
	return r.URL != "" && r.URL == other.URL
}

type BatchResult struct {
	Added   []Task
	Failed  []Selection
	Skipped int
}

func (e *Engine) EnqueueSelection(ctx context.Context, dir string, items []Selection) ([]Task, error) {
	result, err := e.EnqueueBatch(ctx, dir, items)
	return result.Added, err
}

// EnqueueBatch serializes duplicate checks and reservations across desktop
// clicks. A failure for one name does not strand already queued siblings.
func (e *Engine) EnqueueBatch(ctx context.Context, dir string, items []Selection) (BatchResult, error) {
	if !filepath.IsAbs(dir) {
		return BatchResult{Failed: items}, errors.New(errMsgInvalidDownloadDestination)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return BatchResult{Failed: items}, err
	}
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	var pending []Selection
	var bytes int64
	tasks := e.Tasks()
next:
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return BatchResult{Failed: items}, err
		}
		for _, t := range tasks {
			if t.State == StateCanceled || !item.Resource.SameAsset(t.Resource) {
				continue
			}
			if t.State != StateCompleted {
				continue next
			}
			if item.Resource.SHA256 != "" && !strings.EqualFold(item.Resource.SHA256, t.FinalSHA256) {
				continue
			}
			info, err := os.Stat(t.Path)
			if err == nil && info.Mode().IsRegular() && info.Size() == t.Committed {
				continue next
			}
		}
		for _, prev := range pending {
			if prev.Resource.SameAsset(item.Resource) {
				continue next
			}
		}
		if n := item.Resource.Size; n > 0 {
			if n > math.MaxInt64-bytes {
				return BatchResult{Failed: items}, ErrDiskSpace
			}
			bytes += n
		}
		pending = append(pending, item)
	}
	result := BatchResult{Skipped: len(items) - len(pending)}
	if len(pending) == 0 {
		return result, nil
	}
	if _, err := directoryBudget(dir, bytes); err != nil {
		result.Failed = pending
		return result, err
	}
	reserved := reservedPaths(tasks)

	var failures []error
	for i, item := range pending {
		if err := ctx.Err(); err != nil {
			result.Failed = append(result.Failed, pending[i:]...)
			failures = append(failures, err)
			break
		}
		t, err := e.enqueueIn(ctx, item.Resource, dir, item.Name, reserved)
		if err != nil {
			result.Failed = append(result.Failed, item)
			failures = append(failures, fmt.Errorf("%s: %w", item.Name, err))
			continue
		}
		result.Added = append(result.Added, t)
		reserved[strings.ToLower(t.Path)] = true
	}
	return result, errors.Join(failures...)
}

func reservedPaths(tasks []Task) map[string]bool {
	reserved := make(map[string]bool)
	for _, t := range tasks {
		if t.State != StateCompleted && t.State != StateCanceled {
			reserved[strings.ToLower(t.Path)] = true
		}
	}
	return reserved
}

func (e *Engine) enqueueIn(ctx context.Context, r Resource, dir, name string, reserved map[string]bool) (Task, error) {
	if !filepath.IsAbs(dir) || !filepath.IsLocal(name) || strings.ContainsAny(name, invalidFilenameChars) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.TrimRight(name, trailingNameChars) != name {
		return Task{}, errors.New(errMsgInvalidDownloadDestination)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return Task{}, err
	}
	ext := filepath.Ext(name)
	if strings.HasSuffix(strings.ToLower(name), extTarGz) {
		ext = name[len(name)-7:]
	}
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return Task{}, err
		}
		file := name
		if n > 0 {
			file = fmt.Sprintf(numberedNameFormat, strings.TrimSuffix(name, ext), n, ext)
		}
		dest := filepath.Join(dir, file)
		if reserved[strings.ToLower(dest)] {
			continue
		}
		if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
			return e.enqueue(ctx, r, dest, true)
		} else if err != nil {
			return Task{}, err
		}
	}
}
