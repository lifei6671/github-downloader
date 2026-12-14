package library

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type Schedule struct {
	Auto                     bool
	IncludePrereleases       bool
	CheckHours, MetadataDays int
}
type Progress struct {
	Current                      int64
	Done, Total, Failed, Waiting int
	Issue                        *CheckIssue
}

// CheckIssue carries one representative error for manual batch feedback.
// Never persist raw network errors or send one notification per repository.
type CheckIssue struct {
	Repo, Kind, Reason string
	Cause              error
	RetryAt            time.Time
}

func (l *Library) Interrupt() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopAuto != nil {
		l.stopAuto()
	}
}

// Check runs in a desktop-owned worker. A manual batch has a finite snapshot;
// stopping it leaves completed work and unrelated foreground queries intact.
func (l *Library) Check(ctx context.Context, policy Schedule, manual bool, id int64, progress func(Progress)) error {
	if manual {
		l.mu.Lock()
		if l.manual {
			l.mu.Unlock()
			return nil
		}
		l.manual = true
		if l.stopAuto != nil {
			l.stopAuto()
		}
		l.mu.Unlock()
		defer func() { l.mu.Lock(); l.manual = false; l.mu.Unlock() }()
		l.gate.Lock()
		defer l.gate.Unlock()
	} else {
		if !policy.Auto || !l.gate.TryLock() {
			return nil
		}
		l.mu.Lock()
		if l.manual {
			l.mu.Unlock()
			l.gate.Unlock()
			return nil
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		l.stopAuto = cancel
		l.mu.Unlock()
		defer l.gate.Unlock()
		defer func() { cancel(); l.mu.Lock(); l.stopAuto = nil; l.mu.Unlock() }()
	}
	ctx = network.Background(ctx)
	cards, err := l.Cards(ctx, policy)
	if err != nil {
		return err
	}
	states, err := l.db.RefreshStates(ctx)
	if err != nil {
		return err
	}
	cards = slices.DeleteFunc(cards, func(c Card) bool { return id != 0 && c.ID != id || id == 0 && !c.Tracking })
	slices.SortStableFunc(cards, func(a, b Card) int { return a.Checked.Compare(b.Checked) })
	p := Progress{Total: len(cards)}
	for _, card := range cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.Current = card.ID
		if progress != nil {
			progress(p)
		}
		issue, err := l.checkOne(ctx, card, states[card.ID], manual, policy)
		if err != nil {
			return err
		}
		if issue.Reason != emptyString && (p.Issue == nil || p.Issue.Reason == keyCheckLimited && issue.Reason != keyCheckLimited) {
			p.Issue = &issue
		}
		switch issue.Reason {
		case keyCheckLimited:
			p.Waiting++
		case keyRefreshFailed, keyIdentityChanged:
			p.Failed++
		}
		p.Done++
	}
	if progress != nil {
		p.Current = 0
		progress(p)
	}
	return nil
}

func due(now time.Time, state store.RefreshState, last time.Time, period time.Duration, force bool) bool {
	if now.Before(state.CooldownUntil) {
		return false
	}
	if force {
		return true
	}
	if state.LastError != emptyString && !last.After(state.LastAttemptAt) {
		return !now.Before(state.NextDueAt)
	}
	if state.LastSuccessAt.After(last) {
		last = state.LastSuccessAt
	}
	return last.IsZero() || !now.Before(last.Add(period))
}

func (l *Library) checkOne(ctx context.Context, c Card, states map[string]store.RefreshState, manual bool, policy Schedule) (CheckIssue, error) {
	// Removing an application interrupts automatic work, but a manual batch
	// keeps its original snapshot even when repository metadata is still fresh.
	if manual {
		active, err := l.db.HasEntry(ctx, c.ID)
		if err != nil || !active {
			return CheckIssue{}, err
		}
	}
	owner, name, _ := strings.Cut(c.Repo, slash)
	now := time.Now()
	result := CheckIssue{Repo: c.Repo}
	deferred := func(kind string) CheckIssue {
		state := states[kind]
		return CheckIssue{Repo: c.Repo, Kind: kind, Reason: state.LastError, RetryAt: state.CooldownUntil}
	}
	var writeErr error
	run := func(kind string, interval time.Duration, fn func() error) error {
		state := states[kind]
		state.LastAttemptAt = time.Now()
		err := fn()
		if writeErr != nil {
			return writeErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		at := time.Now()
		if err != nil {
			if state.LastError != keyIdentityChanged {
				state.LastError = problem(err)
			}
			state.FailureCount++
			delay := min(6*time.Hour, (5*time.Minute)<<min(state.FailureCount-1, 7))
			state.CooldownUntil = at.Add(delay + time.Duration(rand.Int64N(int64(time.Minute))))
			if wait := network.RetryAt(err); wait.After(state.CooldownUntil) {
				state.CooldownUntil = wait
			}
			state.NextDueAt = state.CooldownUntil
			if result.Reason == emptyString || result.Reason == keyCheckLimited {
				result = CheckIssue{Repo: c.Repo, Kind: kind, Reason: state.LastError, Cause: err, RetryAt: state.CooldownUntil}
			}
		} else {
			state = store.RefreshState{LastAttemptAt: state.LastAttemptAt, LastSuccessAt: at, NextDueAt: at.Add(interval)}
		}
		if err := l.db.SaveRefresh(ctx, c.ID, kind, state); err != nil {
			return err
		}
		l.Notify()
		return nil
	}
	confirmed, merged := false, false
	metaPeriod := time.Duration(policy.MetadataDays) * 24 * time.Hour
	if due(now, states[repositoryKind], c.Metadata.FetchedAt, metaPeriod, false) {
		err := run(repositoryKind, metaPeriod, func() error {
			r, err := l.client.RepositoryIfChanged(ctx, owner, name, c.Metadata)
			if err != nil {
				return err
			}
			changed := c.RepositoryID != 0 && c.RepositoryID != r.ID
			if changed || c.SharedPath {
				writeErr = l.db.BindReleaseCache(ctx, r.FullName, r.ID)
				if writeErr != nil {
					return writeErr
				}
			}
			if changed {
				return errIdentity
			}
			id, err := l.db.Identify(ctx, c.ID, r.ID, r.FullName)
			writeErr = err
			if err != nil {
				return err
			}
			if c.ID != id {
				merged = true
			}
			c.ID = id
			owner, name, _ = strings.Cut(r.FullName, slash)
			confirmed = true
			writeErr = l.db.Put(ctx, store.RepositoryMetadataKey(id), r)
			return writeErr
		})
		if errors.Is(err, sql.ErrNoRows) {
			// Identify no longer found an active entry from the batch snapshot.
			return result, ctx.Err()
		}
		if err != nil {
			return result, err
		}
	}

	if merged {
		return result, nil
	}
	if manual && result.Reason == emptyString && now.Before(states[repositoryKind].CooldownUntil) {
		result = deferred(repositoryKind)
	}
	if result.Reason == keyIdentityChanged || c.Problem == keyIdentityChanged && !confirmed {
		result.Reason = keyIdentityChanged
		return result, nil
	}
	if result.Reason == keyCheckLimited || states[repositoryKind].LastError == keyCheckLimited && now.Before(states[repositoryKind].CooldownUntil) {
		result.Reason = keyCheckLimited
		return result, nil
	}
	period := time.Duration(policy.CheckHours) * time.Hour
	// /releases/latest only redirects to stable releases. With previews
	// enabled the conditional list request is also the full confirmation.
	if policy.IncludePrereleases {
		state := states[releaseListKind]
		if due(now, state, c.Checked, period, manual) || c.Latest.Tag == emptyString && !now.Before(state.CooldownUntil) {
			err := run(releaseListKind, period, func() error {
				_, err := l.client.Latest(ctx, owner, name, true)
				return err
			})
			return result, err
		}
		if manual && result.Reason == emptyString {
			return deferred(releaseListKind), nil
		}
		return result, nil
	}
	full := 7 * 24 * time.Hour
	pending := c.Candidate != emptyString
	needFull := due(now, states[releaseKind], c.Latest.FetchedAt, full, false) || c.Latest.Tag == emptyString && !now.Before(states[releaseKind].CooldownUntil)
	checkTag := due(now, states[tagKind], c.Checked, period, manual)
	if !needFull && checkTag && !pending && c.Latest.Tag != emptyString && !now.Before(states[releaseKind].CooldownUntil) {
		err := run(tagKind, period, func() error {
			tag, err := l.client.CheckLatest(ctx, owner, name)
			// Only a failed connection permits one manual confirmation through
			// the shared, conditional and budgeted official API client.
			if err != nil {
				if !manual || ctx.Err() != nil || !tagTransportFailure(err) {
					return err
				}
				release, fetchErr := l.client.Latest(ctx, owner, name, false)
				if fetchErr != nil {
					return fetchErr
				}
				tag = release.Tag
			} else {
				pending = tag != c.Latest.Tag
			}
			writeErr = l.db.Put(ctx, key(candidateTagKey, c.ID), tag)
			return writeErr
		})
		if err != nil {
			return result, err
		}
	}
	if needFull || pending && !now.Before(states[releaseKind].CooldownUntil) {
		if err := run(releaseKind, full, func() error {
			_, err := l.client.Latest(ctx, owner, name, false)
			return err
		}); err != nil {
			return result, err
		}
	} else if manual && result.Reason == emptyString && now.Before(states[tagKind].CooldownUntil) {
		result = deferred(tagKind)
	} else if manual && result.Reason == emptyString && now.Before(states[releaseKind].CooldownUntil) {
		result = deferred(releaseKind)
	}
	return result, nil
}

func tagTransportFailure(err error) bool {
	var status *network.StatusError
	if err == nil || errors.Is(err, network.ErrBudget) || errors.Is(err, context.Canceled) || errors.As(err, &status) {
		return false
	}
	var op *net.OpError
	var dns *net.DNSError
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.As(err, &op) || errors.As(err, &dns)
}
