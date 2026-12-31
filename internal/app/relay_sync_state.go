package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const relayProgressKey = "relay.sync.v1"

// This is scheduling information, never proof of installation or authority.
// Preserve the last failure even after a successful repair. An entry outage
// and a successful fixed-commit read can occur during the same operation.
type relayAttempt struct {
	Success, Failure  time.Time
	Reason            string
	Retry, RetryAfter time.Time
}

type relayProgress struct {
	Discovery, File  relayAttempt
	Commit, Digest   string
	AutoRetry        bool
	RejectedRevision int64
}

func (s *relayAttempt) record(now time.Time, err error) {
	s.Retry, s.RetryAfter = time.Time{}, time.Time{}
	if err == nil {
		s.Success = now
		return
	}
	s.Failure, s.Reason = now, network.RouteReason(err)
	s.Retry = now.Add(catalogDelay)
	if retry := catalogRetryAt(err); !retry.IsZero() {
		if !errors.Is(err, network.ErrBackgroundBudget) {
			s.RetryAfter = retry
		}
		if retry.After(s.Retry) {
			s.Retry = retry
		}
	}
}

func (a *App) relayProgress(ctx context.Context) (relayProgress, error) {
	var s relayProgress
	err := a.Store.Get(ctx, relayProgressKey, &s)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return s, err
}

type relayAttemptKind uint8

const (
	relayDiscovery relayAttemptKind = iota
	relayStandalone
	relayMaintenance
	relayInvalidDefinition
)

func (a *App) recordRelayAttempt(ctx context.Context, p github.Publication, result error, kind relayAttemptKind) error {
	if errors.Is(result, context.Canceled) || errors.Is(result, github.ErrMarketMoved) {
		return nil
	}
	// Like the catalog, retain the deadline failure even after the network
	// budget expires. Never use the detached context for network work.
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		write, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		ctx = write
	}
	a.relayFiles.progress.Lock()
	defer a.relayFiles.progress.Unlock()
	s, err := a.relayProgress(ctx)
	if err != nil {
		return err
	}
	r := a.currentRelayState()
	if p.Head != emptyString && r.root.Sequence > p.Sequence {
		return nil
	}
	if kind == relayDiscovery {
		s.Discovery.record(a.catalogNow(), result)
	} else {
		if r.root.Head != p.Head || (result == nil) != (r.active.Head == p.Head) {
			return nil
		}
		// Explicit relay-only refreshes never start background polling.
		s.AutoRetry = result != nil && (kind == relayMaintenance || s.AutoRetry && s.Commit == p.Commit)
		s.Commit, s.Digest = p.Commit, emptyString
		if r.target.File != nil {
			s.Digest = r.target.File.SHA256
		}
		s.File.record(a.catalogNow(), result)
		s.RejectedRevision = emptyCount
		if kind == relayInvalidDefinition {
			s.RejectedRevision = r.target.Revision
			s.AutoRetry = false
			s.File.Retry = time.Time{}
		}
	}
	return a.Store.Put(ctx, relayProgressKey, s)
}

func (a *App) relayRetryAllowed(ctx context.Context, p github.Publication, kind relayAttemptKind) error {
	a.relayFiles.progress.Lock()
	defer a.relayFiles.progress.Unlock()
	s, err := a.relayProgress(ctx)
	if err != nil {
		return err
	}
	r := a.currentRelayState()
	if r.root.Head != p.Head || r.saved.Suspended || r.corrupt {
		return github.ErrMarketMoved
	}
	file := r.target.File
	if file != nil && s.RejectedRevision == r.target.Revision && s.Digest == file.SHA256 {
		return network.ErrMarketFile
	}
	now := a.catalogNow()
	if now.Before(s.File.RetryAfter) || network.IsBackground(ctx) && s.Commit == p.Commit && now.Before(s.File.Retry) {
		// A previous standalone failure has no scheduled retry. When a
		// maintenance run joins its backoff, keep the original deadline
		// and bind the deferred work to the current signed file.
		if kind == relayMaintenance && file != nil && r.active.Head != p.Head && (!s.AutoRetry || s.Commit != p.Commit) {
			if s.Commit != p.Commit {
				s.File.Retry = s.File.RetryAfter
			}
			s.Commit, s.Digest, s.AutoRetry = p.Commit, file.SHA256, true
			s.RejectedRevision = emptyCount
			if err = a.Store.Put(ctx, relayProgressKey, s); err != nil {
				return err
			}
		}
		return ErrCatalogWait
	}
	return nil
}

func (a *App) relayRepairDue(ctx context.Context) bool {
	status := a.RelayUpdateStatus()
	if !status.Authorized || !a.Preferences().Recommendations {
		return false
	}
	if a.relayFiles.repair.Swap(false) {
		return true
	}
	if !status.Pending {
		return false
	}
	r := a.currentRelayState()
	if r.corrupt || r.saved.Suspended || r.target.File == nil || !r.root.Expires.After(time.Now()) {
		return false
	}
	s, err := a.relayProgress(ctx)
	if err != nil {
		a.RecordEvent(relayUpdateEvent, err)
		return false
	}
	return s.AutoRetry && s.Commit == r.root.Commit && s.Digest == r.target.File.SHA256 && !s.File.Retry.IsZero() && !a.catalogNow().Before(s.File.Retry)
}
