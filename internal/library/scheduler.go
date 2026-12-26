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

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type Schedule struct {
	Auto                     bool
	IncludePrereleases       bool
	CheckHours, MetadataDays int
}

func (s Schedule) releaseKind() string {
	if s.IncludePrereleases {
		return releaseListKind
	}
	return releaseKind
}

// Each desktop maintenance pass processes a bounded, serial batch. An
// authenticated release lookup also checks the parent repository's visibility.
const initialReleaseBatch = 20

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

type CheckRequest struct {
	ID       int64
	Manual   bool
	AfterAdd *github.ReleaseCheck
}

// The batch gate owns retry state. Scheduled checks remain due in SQLite.
// Only manual checks need a reminder to bypass the normal freshness interval.
type authRetry struct {
	generation uint64
	previews   bool
	at         time.Time
	failures   int
	manual     map[int64]CheckRequest
}

func (l *Library) AuthPaused() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.authPaused
}

func (l *Library) setAuthPaused(paused bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.authPaused != paused {
		l.authPaused = paused
		l.Notify()
	}
}

func (l *Library) clearAuthRetry() {
	l.retry = authRetry{}
	l.setAuthPaused(false)
}

// ErrNotSent is specific to credential exchanges, including the refresh
// after a 401. Ordinary repository connection failures must stay per app.
func retryableAuthFailure(err error) bool {
	return errors.Is(err, network.ErrNotSent) || errors.Is(err, auth.ErrActive)
}

func accountUnavailable(err error) bool {
	return errors.Is(err, auth.ErrReconnect) || errors.Is(err, auth.ErrStorage) || errors.Is(err, auth.ErrChanged)
}

func (l *Library) pauseChecks(generation uint64, policy Schedule, request CheckRequest, remaining []Card) {
	r := &l.retry
	r.generation, r.previews = generation, policy.IncludePrereleases
	if now := time.Now(); !now.Before(r.at) {
		r.at = now.Add(time.Minute << min(r.failures, maxBackoffShift))
		r.failures++
	}
	if request.Manual {
		if r.manual == nil {
			r.manual = make(map[int64]CheckRequest)
		}
		// Never retain visibility proofs from an earlier batch.
		request.AfterAdd = nil
		for _, card := range remaining {
			r.manual[card.ID] = request
		}
	}
	l.setAuthPaused(true)
}

// Check runs in a desktop-owned worker. A manual batch has a finite snapshot;
// stopping it leaves completed work and unrelated foreground queries intact.
func (l *Library) Check(ctx context.Context, policy Schedule, manual bool, id int64, progress func(Progress)) error {
	return l.CheckWithSubscriptions(ctx, policy, CheckRequest{ID: id, Manual: manual}, progress, nil)
}

// CheckWithSubscriptions keeps the optional subscription pass inside the same
// cancellation and foreground priority boundary as ordinary version checks.
func (l *Library) CheckWithSubscriptions(ctx context.Context, policy Schedule, request CheckRequest, progress func(Progress), after func(context.Context) error) error {
	manual, id := request.Manual, request.ID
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
		if !l.gate.TryLock() {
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
	if request.AfterAdd != nil {
		ctx = request.AfterAdd.Context(ctx)
	} else {
		ctx = github.WithReleaseCheck(ctx)
	}
	generation := l.client.AccountGeneration()
	if l.retry.generation != generation || l.retry.previews != policy.IncludePrereleases {
		l.clearAuthRetry()
	}
	if !manual && !policy.Auto && len(l.retry.manual) == emptyCount {
		l.clearAuthRetry()
		if after != nil {
			return after(ctx)
		}
		return nil
	}
	if !manual && time.Now().Before(l.retry.at) {
		return nil
	}
	entries, err := l.db.CheckEntries(ctx, id)
	if err != nil {
		return err
	}
	states, err := l.refreshStates(ctx, id)
	if err != nil {
		return err
	}
	cards, err := l.buildCards(ctx, policy, entries, states, func(c store.Entry) bool {
		if id != unsetID {
			return c.ID != id
		}
		if retry, ok := l.retry.manual[c.ID]; !manual && ok {
			return !c.Tracking && retry.ID == unsetID
		}
		return !c.Tracking || !manual && !policy.Auto
	})
	if err != nil {
		return err
	}
	kind := policy.releaseKind()
	slices.SortStableFunc(cards, func(a, b Card) int {
		if !manual && a.Checked.IsZero() && b.Checked.IsZero() {
			// Fresh imports precede retries for repositories without releases.
			return states[a.ID][kind].LastAttemptAt.Compare(states[b.ID][kind].LastAttemptAt)
		}
		return a.Checked.Compare(b.Checked)
	})
	remaining := initialReleaseBatch
	p := Progress{Total: len(cards)}
	for index, card := range cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		if generation != l.client.AccountGeneration() {
			l.clearAuthRetry()
			return nil
		}
		current := request
		if retry, ok := l.retry.manual[card.ID]; !manual && ok {
			current = retry
		}
		state := states[card.ID]
		// A store observation already supplied the release. Do not spend a
		// first-check request on the maintenance wake following a download.
		if !current.Manual && card.Checked.IsZero() {
			observed := state[store.MarketImport].LastSuccessAt
			if h := card.Last(); h.CatalogOrigin != emptyString && h.CompletedAt.After(observed) {
				observed = h.CompletedAt
			}
			if !observed.IsZero() && time.Since(observed) < time.Duration(policy.CheckHours)*time.Hour {
				p.Done++
				continue
			}
		}
		fallback := state[initialReleaseKey].NextDueAt
		if !current.Manual && !fallback.IsZero() && card.Checked.IsZero() && card.Latest.Tag == emptyString && card.Problem != keyIdentityChanged {
			release := state[kind]
			now := time.Now()
			// The persisted attempt survives restarts. An anonymous failure
			// returns to the original staggered date, even after backoff ends.
			attempted := release.LastError != keyCheckLimited && !release.LastAttemptAt.Before(card.AddedAt)
			if remaining == emptyCount || now.Before(release.CooldownUntil) || now.Before(state[repositoryKind].CooldownUntil) ||
				attempted && now.Before(fallback) && !l.client.Authenticated() {
				p.Done++
				continue
			}
			remaining--
		}
		p.Current = card.ID
		if progress != nil {
			progress(p)
		}
		issue, err := l.checkOne(ctx, card, state, current, policy, generation)
		if err != nil {
			switch {
			case retryableAuthFailure(err):
				l.pauseChecks(generation, policy, request, cards[index:])
				return nil
			case accountUnavailable(err):
				l.clearAuthRetry()
				return nil
			}
			return err
		}
		delete(l.retry.manual, card.ID)
		if issue.Reason != emptyString && (p.Issue == nil || p.Issue.Reason == keyCheckLimited && issue.Reason != keyCheckLimited) {
			p.Issue = &issue
		}
		switch issue.Reason {
		case keyCheckLimited:
			p.Waiting++
			remaining = emptyCount
		case keyRefreshFailed, keyIdentityChanged:
			p.Failed++
		}
		p.Done++
	}
	if !manual || id == unsetID || len(l.retry.manual) == emptyCount {
		l.clearAuthRetry()
	}
	if progress != nil {
		p.Current = emptyCount
		progress(p)
	}
	if after != nil && ctx.Err() == nil {
		return after(ctx)
	}
	return nil
}

// A saved REST limit describes the principal used at the time of the
// failure. Re-evaluate it for the current session, including pre-login rows.
// Keep LastError until the retry so even a recent manual failure is due.
func (l *Library) refreshStates(ctx context.Context, id int64) (map[int64]map[string]store.RefreshState, error) {
	states, err := l.db.RefreshStatesFor(ctx, id)
	if err != nil || l.client == nil {
		return states, err
	}
	retry, ok := l.client.BackgroundAPIRetryAt()
	if ok {
		for _, row := range states {
			for kind, state := range row {
				if state.LastError == keyCheckLimited && (kind == repositoryKind || kind == releaseKind || kind == releaseListKind) {
					state.CooldownUntil, state.NextDueAt = retry, retry
					row[kind] = state
				}
			}
		}
	}
	return states, nil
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

func (l *Library) checkOne(ctx context.Context, c Card, states map[string]store.RefreshState, request CheckRequest, policy Schedule, generation uint64) (CheckIssue, error) {
	manual := request.Manual
	// Removing an application interrupts automatic work, but a manual batch
	// keeps its original snapshot even when repository metadata is still fresh.
	if manual {
		active, err := l.db.HasEntry(ctx, c.ID)
		if err != nil || !active {
			return CheckIssue{}, err
		}
	}
	owner, name, _ := strings.Cut(c.Repo, slash)
	// Add just confirmed this repository. Keep that proof for the first release.
	afterAdd := request.AfterAdd != nil && request.ID == c.ID
	if manual && !afterAdd {
		if cache, ok := l.client.(interface {
			InvalidateReleasePreview(context.Context, string, string) error
		}); ok {
			if err := cache.InvalidateReleasePreview(ctx, owner, name); err != nil {
				return CheckIssue{}, err
			}
		}
	}
	now := time.Now()
	result := CheckIssue{Repo: c.Repo}
	deferred := func(kind string) CheckIssue {
		state := states[kind]
		return CheckIssue{Repo: c.Repo, Kind: kind, Reason: state.LastError, RetryAt: state.CooldownUntil}
	}
	var writeErr error
	cache, _ := l.client.(repositoryReleaseCache)
	identityChanged := func() error {
		if cache != nil && c.RepositoryID > unsetID {
			writeErr = cache.InvalidateRepositoryRelease(ctx, owner, name, c.RepositoryID)
		}
		return errIdentity
	}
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
		if generation != l.client.AccountGeneration() {
			return auth.ErrChanged
		}
		if retryableAuthFailure(err) || accountUnavailable(err) {
			return err
		}
		at := time.Now()
		if err == nil && !l.retry.at.IsZero() {
			l.retry.at = time.Time{}
			l.retry.failures = emptyCount
			l.setAuthPaused(false)
		}
		if err != nil {
			// An authenticated latest lookup can also discover a recycled
			// path. Block both tracking modes until the parent is rechecked.
			if errors.Is(err, errIdentity) && kind != repositoryKind {
				kind = repositoryKind
				state = states[kind]
				state.LastAttemptAt = at
			}
			// A local quota refusal sends no request. Stop the import batch
			// without persisting a per-repository failure across principals.
			var status *network.StatusError
			if !manual && !states[initialReleaseKey].NextDueAt.IsZero() && c.Checked.IsZero() &&
				errors.Is(err, network.ErrBudget) && !errors.As(err, &status) {
				result = CheckIssue{Repo: c.Repo, Kind: kind, Reason: keyCheckLimited, Cause: err, RetryAt: network.RetryAt(err)}
				return nil
			}
			if state.LastError != keyIdentityChanged {
				state.LastError = problem(err)
			}
			state.FailureCount++
			delay := min(maxBackoffHours*time.Hour, (initialBackoffMinutes*time.Minute)<<min(state.FailureCount-firstFailure, maxBackoffShift))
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
	period := time.Duration(policy.CheckHours) * time.Hour
	metaPeriod := time.Duration(policy.MetadataDays) * hoursPerDay * time.Hour
	metaState := states[repositoryKind]
	// Imports can carry a recent timestamp without a complete repository.
	// Once checked, respect the schedule even if GitHub reports no language.
	incomplete := c.Metadata.Stars == nil || c.Metadata.Language == emptyString && c.Metadata.DefaultBranch == emptyString
	repair := incomplete && metaState.NextDueAt.IsZero()
	if repair && !manual && !states[initialReleaseKey].NextDueAt.IsZero() {
		// Keep the first release batch for imported stars within its budget.
		repair = !c.Checked.IsZero() && due(now, states[policy.releaseKind()], c.Checked, period, false)
	}
	recheck := manual && request.ID != unsetID
	if !afterAdd && due(now, metaState, c.Metadata.FetchedAt, metaPeriod, recheck || repair) {
		ctx = github.ForRepositoryCheck(ctx)
		err := run(repositoryKind, metaPeriod, func() error {
			previous := c.Metadata
			if incomplete {
				// A 304 cannot supply missing fields.
				previous.ETag, previous.LastModified = emptyString, emptyString
			}
			r, err := l.client.RepositoryIfChanged(ctx, owner, name, previous)
			if err != nil {
				return err
			}
			changed := c.RepositoryID != unsetID && c.RepositoryID != r.ID
			if changed || c.SharedPath {
				writeErr = l.db.BindReleaseCache(ctx, r.FullName, r.ID)
				if writeErr != nil {
					return writeErr
				}
			}
			if changed {
				return identityChanged()
			}
			id, err := l.db.Identify(ctx, c.ID, r.ID, r.FullName)
			if errors.Is(err, store.ErrUnconfirmedHistory) {
				return errIdentity
			}
			writeErr = err
			if err != nil {
				return err
			}
			if c.ID != id {
				merged = true
			}
			c.ID, c.RepositoryID = id, r.ID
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
	// Authenticated release reads would retry the same failed parent lookup.
	signedIn := l.client.Authenticated()
	if signedIn && (result.Reason == keyRefreshFailed || now.Before(metaState.CooldownUntil)) {
		return result, nil
	}
	// Latest must still make a live request for the tracker and subscriptions.
	// A previous card ID alone is not proof of the response's owner.
	latest := func() (github.Release, error) {
		// Fresh metadata can skip the parent step in a long batch. Keep the
		// authenticated lookup and its identity comparison in one live check.
		ctx = github.ForRepositoryCheck(ctx)
		r, err := l.client.Latest(ctx, owner, name, policy.IncludePrereleases)
		if cache == nil || c.RepositoryID == unsetID {
			return r, err
		}
		id := cache.ConfirmedRepositoryID(ctx, owner, name)
		if id != unsetID && id != c.RepositoryID {
			if writeErr = l.db.BindReleaseCache(ctx, owner+slash+name, id); writeErr != nil {
				return github.Release{}, writeErr
			}
			return github.Release{}, identityChanged()
		}
		if err != nil || id == unsetID || r.ID <= unsetID {
			return r, err
		}
		writeErr = cache.SaveRepositoryRelease(ctx, id, r, emptyString, policy.IncludePrereleases)
		return r, writeErr
	}
	// A signed-in check confirms the release directly through REST. Only
	// anonymous stable checks need the lightweight webpage probe below.
	if policy.IncludePrereleases || signedIn {
		kind := policy.releaseKind()
		state := states[kind]
		if due(now, state, c.Checked, period, manual) || (c.Latest.LegacyOrder || c.Latest.Tag == emptyString || c.Candidate != emptyString) && !now.Before(state.CooldownUntil) {
			err := run(kind, period, func() error {
				_, err := latest()
				return err
			})
			return result, err
		}
		if manual && result.Reason == emptyString {
			return deferred(kind), nil
		}
		return result, nil
	}
	full := fullCheckDays * hoursPerDay * time.Hour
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
				release, fetchErr := latest()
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
			_, err := latest()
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

const (
	firstFailure      = 1
	fullCheckDays     = 7
	initialReleaseKey = "initial_release"
)
