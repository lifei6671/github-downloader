package downloader

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"strings"

	"github.com/lifei6671/github-downloader/internal/store"
)

var ErrSubscriptionQueue = errors.New(errMsgQueueFull)
var ErrAssetChanged = errors.New(errMsgAssetChanged)

func (r Resource) matchesSubscriptionTask(t Task) bool {
	old := t.Resource
	if old.ReleaseID != r.ReleaseID || old.AssetID != r.AssetID || !r.SameAsset(old) {
		return false
	}
	if old.RepositoryID != r.RepositoryID {
		// A manual API download can predate library enrollment. Match it
		// only against the same official asset, without upgrading the task's
		// stored identity or inferring identity from its URL alone.
		if old.RepositoryID != unsetID || r.RepositoryID <= unsetID || t.Origin != emptyString ||
			old.DigestSource != sourceOfficialAPI || r.DigestSource != sourceOfficialAPI ||
			r.ReleaseID <= unsetID || r.AssetID <= unsetID || r.URL == emptyString || old.URL != r.URL || old.Size != r.Size {
			return false
		}
		if r.SHA256 != emptyString || old.SHA256 != emptyString {
			if !strings.EqualFold(r.SHA256, old.SHA256) {
				return false
			}
		} else if r.UpdatedAt == emptyString || old.UpdatedAt != r.UpdatedAt {
			return false
		}
	}
	if t.State != StateCompleted {
		return (Selection{Resource: r}).acceptsDigests(old, t.ExpectedSHA256)
	}
	return r.SHA256 == emptyString || strings.EqualFold(r.SHA256, t.FinalSHA256)
}

// MatchesHistory checks content after the store has matched all three official IDs.
func (r Resource) MatchesHistory(h store.History) bool {
	if r.Size != h.Size {
		return false
	}
	if r.SHA256 != emptyString {
		return strings.EqualFold(r.SHA256, h.FinalSHA256)
	}
	return r.UpdatedAt == h.UpdatedAt
}

// SubscriptionTaskID is a planning hint. The queue must recheck the task
// under enqueueMu before a resource excluded from the limits can be linked.
func (e *Engine) SubscriptionTaskID(r Resource) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.tasks {
		if t.State != StateCanceled && r.matchesSubscriptionTask(t) {
			return t.ID
		}
	}
	return emptyString
}

func (e *Engine) EnqueueSubscription(ctx context.Context, c store.Authorization, item Selection, linkTaskID string) (Task, bool, error) {
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	r := item.Resource
	if r.RepositoryID <= unsetID || r.ReleaseID <= unsetID || r.AssetID <= unsetID ||
		r.RepositoryID != c.RepositoryID || r.ReleaseID != c.ReleaseID || r.AssetID != c.AssetID || r.Size < emptyBytes || r.DigestSource != sourceOfficialAPI {
		return Task{}, false, ErrAssetChanged
	}
	tasks := e.Tasks()
	pending := emptyCount
	conflict := false
	for _, t := range tasks {
		if t.Origin != emptyString && t.State != StateCompleted && t.State != StateFailed && t.State != StateCanceled {
			pending++
		}
		if linkTaskID != emptyString && t.ID != linkTaskID {
			continue
		}
		if (t.State != StateCanceled || linkTaskID != emptyString) && r.matchesSubscriptionTask(t) {
			state := store.DispatchLinked
			if t.State == StateCompleted || t.State == StateFailed || t.State == StateCanceled {
				state = store.DispatchState(strings.ToLower(t.State))
			}
			return t, false, e.db.CommitDispatch(ctx, c, c.Fingerprint, t.ID, state, nil)
		}
		// A manual task may have started after planning. If it cannot enforce
		// this selection, keep looking for a compatible task before asking.
		if t.State != StateCanceled && t.State != StateCompleted && t.Resource.RepositoryID == r.RepositoryID &&
			t.Resource.ReleaseID == r.ReleaseID && t.Resource.AssetID == r.AssetID {
			conflict = true
		}
	}
	prev, err := e.db.SubscriptionAsset(ctx, c.RepositoryID, c.ReleaseID, c.AssetID)
	if err != nil {
		return Task{}, false, err
	}
	if prev.TaskID != emptyString && (c.State != store.AuthorizationApproved || prev.Fingerprint == c.Fingerprint) {
		return Task{}, false, nil
	}
	h, err := e.db.AssetHistory(ctx, c.RepositoryID, c.ReleaseID, c.AssetID)
	if err == nil {
		if !r.MatchesHistory(h) {
			if c.State != store.AuthorizationApproved {
				return Task{}, false, ErrAssetChanged
			}
		} else {
			return Task{}, false, e.db.CommitDispatch(ctx, c, c.Fingerprint, h.TaskID, store.DispatchCompleted, nil)
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Task{}, false, err
	}
	if linkTaskID != emptyString {
		return Task{}, false, store.ErrStaleSubscription
	}
	if conflict && c.State != store.AuthorizationApproved {
		return Task{}, false, ErrAssetChanged
	}
	if pending >= subscriptionQueueLimit {
		return Task{}, false, ErrSubscriptionQueue
	}
	dest, err := destinationPath(ctx, c.Directory, item.Name, reservedPaths(tasks))
	if err != nil {
		return Task{}, false, err
	}
	if err = checkSubscriptionSpace(tasks, filepath.Dir(dest), r.Size); err != nil {
		return Task{}, false, err
	}
	t, err := prepareTask(r, dest, true)
	if err != nil {
		return Task{}, false, err
	}
	t.Origin = c.Kind
	t.SubscriptionIntentID = c.Fingerprint
	if err = e.db.CommitDispatch(ctx, c, t.SubscriptionIntentID, t.ID, store.DispatchLinked, t); err != nil {
		return Task{}, false, err
	}
	e.publishTask(t)
	return t, true, nil
}

// Workers start after the batch notification. Free space therefore still
// includes bytes promised to earlier tasks, even across release directories.
func checkSubscriptionSpace(tasks []Task, dir string, size int64) error {
	required := size
	for _, t := range tasks {
		if t.Origin == emptyString || t.State == StateCompleted || t.State == StateFailed || t.State == StateCanceled ||
			t.State == StatePaused && !t.ResumeOnStartup {
			continue
		}
		written := max(t.Committed, t.Transferred, emptyBytes)
		if t.Resource.Size <= written {
			continue
		}
		remaining := t.Resource.Size - written
		if other := filepath.Dir(t.Path); other != dir && !sameVolume(dir, other) {
			continue
		}
		if remaining > math.MaxInt64-required {
			return ErrDiskSpace
		}
		required += remaining
	}
	if required == size {
		return nil // prepareTask checks the individual file.
	}
	_, err := directoryBudget(dir, required)
	return err
}

const (
	errMsgAssetChanged     = "subscription asset changed"
	errMsgQueueFull        = "subscription queue full"
	subscriptionQueueLimit = 50
)
