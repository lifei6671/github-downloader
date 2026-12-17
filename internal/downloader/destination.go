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

func (r Resource) officialDigest() bool {
	return (r.DigestSource == sourceOfficialAPI || r.DigestSource == sourceOfficialWeb) && len(r.SHA256) == sha256HexLength
}

// SameAsset rejects republished assets even if the original URL is reused.
func (r Resource) SameAsset(other Resource) bool {
	if r.RepositoryID != unsetID && other.RepositoryID != unsetID && r.RepositoryID != other.RepositoryID ||
		r.Owner != emptyString && other.Owner != emptyString && !strings.EqualFold(r.Owner, other.Owner) ||
		r.Repo != emptyString && other.Repo != emptyString && !strings.EqualFold(r.Repo, other.Repo) ||
		r.Tag != emptyString && other.Tag != emptyString && r.Tag != other.Tag ||
		r.ReleaseID != unsetID && other.ReleaseID != unsetID && r.ReleaseID != other.ReleaseID ||
		r.Size >= emptyBytes && other.Size >= emptyBytes && r.Size != other.Size ||
		r.SHA256 != emptyString && other.SHA256 != emptyString && !strings.EqualFold(r.SHA256, other.SHA256) {
		return false
	}
	// A description edit changes updated_at without changing the file.
	// Only matching official digests and a known identity prove that case.
	if r.UpdatedAt != emptyString && other.UpdatedAt != emptyString && r.UpdatedAt != other.UpdatedAt {
		return r.ReleaseID > unsetID && r.ReleaseID == other.ReleaseID && r.AssetID > unsetID && r.AssetID == other.AssetID &&
			r.Size >= emptyBytes && r.Size == other.Size && r.officialDigest() && other.officialDigest()
	}
	if r.AssetID != unsetID && other.AssetID != unsetID {
		return r.AssetID == other.AssetID
	}
	return r.URL != emptyString && r.URL == other.URL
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
	if err := os.MkdirAll(dir, downloadDirMode); err != nil {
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
			if item.Resource.SHA256 != emptyString && !strings.EqualFold(item.Resource.SHA256, t.FinalSHA256) {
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
		if n := item.Resource.Size; n > firstIndex {
			if n > math.MaxInt64-bytes {
				return BatchResult{Failed: items}, ErrDiskSpace
			}
			bytes += n
		}
		pending = append(pending, item)
	}
	result := BatchResult{Skipped: len(items) - len(pending)}
	if len(pending) == emptyCount {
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
			failures = append(failures, fmt.Errorf(destinationErrorFormat, item.Name, err))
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
	dest, err := destinationPath(ctx, dir, name, reserved)
	if err != nil {
		return Task{}, err
	}
	return e.enqueue(ctx, r, dest, true)
}

func destinationPath(ctx context.Context, dir, name string, reserved map[string]bool) (string, error) {
	if !filepath.IsAbs(dir) || !filepath.IsLocal(name) || strings.ContainsAny(name, invalidFilenameChars) ||
		strings.IndexFunc(name, unicode.IsControl) >= firstIndex || strings.TrimRight(name, trailingNameChars) != name {
		return emptyString, errors.New(errMsgInvalidDownloadDestination)
	}
	if err := os.MkdirAll(dir, downloadDirMode); err != nil {
		return emptyString, err
	}
	ext := filepath.Ext(name)
	if strings.HasSuffix(strings.ToLower(name), extTarGz) {
		ext = name[len(name)-len(extTarGz):]
	}
	for n := firstIndex; ; n++ {
		if err := ctx.Err(); err != nil {
			return emptyString, err
		}
		file := name
		if n > firstIndex {
			file = fmt.Sprintf(numberedNameFormat, strings.TrimSuffix(name, ext), n, ext)
		}
		dest := filepath.Join(dir, file)
		if reserved[strings.ToLower(dest)] {
			continue
		}
		if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
			return dest, nil
		} else if err != nil {
			return emptyString, err
		}
	}
}

const (
	destinationErrorFormat = "%s: %w"
	downloadDirMode        = 0755
)
