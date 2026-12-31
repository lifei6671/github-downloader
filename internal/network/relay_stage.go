package network

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	relayGroupLimit        = 3
	relayAttemptLimit      = 5
	relayQueueBudget       = 2 * time.Second
	relayLimitMessage      = "relay attempt limit reached"
	relayReplayMessage     = "relay transport requires another attempt"
	relayEndpointSeparator = "\n"
)

var errRelayLimit = errors.New(relayLimitMessage)
var errRelayReplay = errors.New(relayReplayMessage)

type RelayExclusion string

const (
	excludeBusy        RelayExclusion = "busy"
	excludeRotation    RelayExclusion = "rotation"
	excludeUnavailable RelayExclusion = "unavailable"
	excludeCooling     RelayExclusion = "cooling"
	excludeBudget      RelayExclusion = "budget"
	excludeFallback    RelayExclusion = "fallback"
	excludeCustom      RelayExclusion = "custom"
)

// RelayRound persists consumed permissions and local selection evidence.
// A new invocation creates a new round. Automatic restarts reuse this one.
type RelayRound struct {
	Attempts                                  int
	QueueWait                                 time.Duration
	Comparable                                bool
	Exclusion                                 RelayExclusion
	Static, Proposed, FirstAttempt, FirstSend string
	Groups                                    [relayGroupLimit]string
	// One canonical endpoint per line keeps task snapshots comparable and
	// immutable. Only the file bound to this task has been refused.
	TooLarge string `json:",omitempty"`
}

// NextRound renews attempt budgets without forgetting task-specific 413s.
func (r RelayRound) NextRound() RelayRound {
	return RelayRound{TooLarge: r.TooLarge}
}

func (r RelayRound) permits(src RelaySource) bool {
	if r.TooLarge != emptyString && slices.Contains(strings.Split(r.TooLarge, relayEndpointSeparator), src.identity()) {
		return false
	}
	if IsCustomRelay(src.ID) {
		return true
	}
	return r.Attempts < relayAttemptLimit && (slices.Contains(r.Groups[:], src.Group) || slices.Contains(r.Groups[:], emptyString))
}

func (r *RelayRound) exclude(reason RelayExclusion) {
	if r.Exclusion == emptyString && r.FirstAttempt == emptyString {
		r.Exclusion = reason
	}
}

type roundSaveError struct{ error }

func (e *roundSaveError) Unwrap() error { return e.error }

type relayStageKey struct{}
type relayStage struct {
	parent     context.Context
	starts     int
	lead       *relayState
	segment    []string
	rotating   bool
	policy     AssetPolicy
	queue      time.Duration
	active     *relayAttempt
	resume     bool
	persistErr error
}

func (stage *relayStage) waitContext(parent context.Context) (context.Context, func()) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(parent, stage.queue)
	return ctx, func() {
		cancel()
		stage.queue = max(noDelay, stage.queue-time.Since(started))
		stage.policy.Round.QueueWait = relayQueueBudget - stage.queue
	}
}

func (setup *assetSetup) dnsExhausted() bool {
	setup.mu.Lock()
	defer setup.mu.Unlock()
	return setup.dnsLeft <= noDelay
}
func (stage *relayStage) charge(src RelaySource) error {
	next := *stage.policy.Round
	if !next.permits(src) {
		return errRelayLimit
	}
	if next.FirstAttempt == emptyString {
		next.FirstAttempt = src.ID
	}
	if !IsCustomRelay(src.ID) {
		next.Attempts++
		if !slices.Contains(next.Groups[:], src.Group) {
			next.Groups[slices.Index(next.Groups[:], emptyString)] = src.Group
		}
	}
	return stage.saveRound(next)
}

func (stage *relayStage) rejectSize(src RelaySource) error {
	next := *stage.policy.Round
	if next.TooLarge != emptyString {
		next.TooLarge += relayEndpointSeparator
	}
	next.TooLarge += src.identity()
	return stage.saveRound(next)
}

func (stage *relayStage) saveRound(next RelayRound) error {
	if save := stage.policy.SaveRound; save != nil {
		if err := save(next); err != nil {
			stage.persistErr = err
			return err
		}
	}
	*stage.policy.Round = next
	return nil
}

func (state *relayState) fits(size int64) bool {
	limit := state.choice.MaxFileBytes
	return limit == emptyCount || size > emptyCount && size <= limit
}

// Keep a value snapshot on official dials: a detached net/http dial may
// finish after the downloader starts another attempt with the same round.
type relayRequirements struct {
	size, offset int64
	resume       bool
	round        RelayRound
}

func (p AssetPolicy) requirements(resume bool) relayRequirements {
	req := relayRequirements{size: p.Size, offset: p.Offset, resume: resume}
	if p.Round != nil {
		req.round = *p.Round
	}
	return req
}

func (state *relayState) exclusion(req relayRequirements, now time.Time) RelayExclusion {
	if state == nil || state.disabled || !state.fits(req.size) {
		return excludeUnavailable
	}
	if !state.available(now) || !state.health.allowed(req.resume, now) {
		return excludeCooling
	}
	src := state.status.RelaySource
	if _, correction := state.conflict(); correction {
		state.budget.mu.Lock()
		active := state.budget.correctionTrial[src.identity()] != nil
		state.budget.mu.Unlock()
		if req.resume || active {
			return excludeUnavailable
		}
	}
	if !req.round.permits(src) || req.round.QueueWait >= relayQueueBudget || !state.budget.usage.available(src, req.size-req.offset, now) {
		return excludeBudget
	}
	return emptyString
}

func (s *Service) eligibleRelaysLocked(order []string, failed string, req relayRequirements, evidence *RelayRound) []RelaySource {
	if !s.relayEnabled {
		return nil
	}
	now := time.Now()
	var sources []RelaySource
	for _, id := range order {
		state := s.relays[id]
		if id == failed || state != nil && state.disabled {
			continue
		}
		if reason := state.exclusion(req, now); reason != emptyString {
			if evidence != nil && len(sources) == emptyCount {
				evidence.exclude(reason)
			}
			continue
		}
		sources = append(sources, state.status.RelaySource)
	}
	return sources
}

// One child setup clock covers the whole relay block. DNS and slot waits
// pause only the connection clock. A shorter parent wall clock remains hard.
// Stop selection timers on accepted headers and leave the stream alive.
func (s *Service) openRelays(req *http.Request, policy AssetPolicy, officialLater bool) (res *http.Response, id string, err error) {
	if policy.Round == nil {
		policy.Round = &RelayRound{}
	}
	stage := &relayStage{parent: req.Context(), policy: policy, queue: relayQueueBudget - policy.Round.QueueWait, resume: req.Header.Get(headerRange) != emptyString}
	if policy.AfterBodyFailure || req.Context().Value(setupKey{}).(*assetSetup).attempted {
		policy.Round.exclude(excludeFallback)
	}
	s.mu.Lock()
	sources := s.eligibleRelaysLocked(policy.RelayOrder, policy.FailedSource, policy.requirements(stage.resume), policy.Round)
	s.rotateLocked(stage, sources)
	if len(sources) > emptyCount && !stage.rotating {
		ranked := s.rankLocked(sources, stage)
		if policy.Round.Static == emptyString {
			if IsCustomRelay(sources[firstIndex].ID) {
				policy.Round.exclude(excludeCustom)
			}
			policy.Round.Static = sources[firstIndex].ID
			policy.Round.Proposed = ranked[firstIndex].ID
		}
		if s.trialRanking {
			sources = ranked
		}
	} else if stage.rotating && policy.Round.Static == emptyString {
		policy.Round.Static = sources[firstIndex].ID
		policy.Round.Proposed = policy.Round.Static
		policy.Round.exclude(excludeRotation)
	}
	s.mu.Unlock()
	if len(sources) == emptyCount {
		return nil, sourceOfficial, errNoAvailableRelay
	}
	ctx := context.WithValue(req.Context(), relayStageKey{}, stage)
	parent := ctx.Value(setupKey{}).(*assetSetup)
	split := officialLater && slices.ContainsFunc(sources, func(src RelaySource) bool { return IsExtensionRelay(src.ID) })
	if split {
		parent.mu.Lock()
		if !parent.timer.Stop() {
			parent.mu.Unlock()
			return nil, sourceOfficial, context.DeadlineExceeded
		}
		left, dns := time.Until(parent.deadline), parent.dnsLeft
		parent.mu.Unlock()
		connect := left / connectionBudgetDivisor
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		child := &assetSetup{deadline: time.Now().Add(connect), timer: time.AfterFunc(connect, cancel), dnsLeft: dns / connectionBudgetDivisor, queries: make(map[string]*dnsQuery), failedDials: make(map[string]bool), attempted: parent.attempted, onSwitch: parent.onSwitch}
		var wall *time.Timer
		if deadline, ok := ctx.Deadline(); ok {
			wall = time.AfterFunc(time.Until(deadline)/connectionBudgetDivisor, cancel)
		}
		ctx = context.WithValue(ctx, setupKey{}, child)
		defer func() {
			child.mu.Lock()
			stopped := child.timer.Stop()
			child.timer = nil
			remaining := max(noDelay, time.Until(child.deadline))
			dnsSpent := dns/connectionBudgetDivisor - child.dnsLeft
			child.mu.Unlock()
			if wall != nil && !wall.Stop() {
				stopped = false
			}
			parent.mu.Lock()
			parent.attempted = child.attempted
			parent.dnsLeft -= dnsSpent
			remaining += left - connect
			parent.deadline = time.Now().Add(remaining)
			parent.timer.Reset(remaining)
			parent.mu.Unlock()
			if !stopped || ctx.Err() != nil || err != nil {
				cancel()
				if res != nil {
					res.Body.Close()
					FinishAsset(res, RelayNeutral)
					res = nil
					err = context.DeadlineExceeded
				}
				return
			}
			if body, ok := res.Body.(*assetBody); ok {
				body.cancel = cancel
			} else {
				res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
			}
		}()
	}
	res, id, err = s.doRelays(req.WithContext(ctx), stage, sources)
	if stage.persistErr != nil {
		err = &roundSaveError{stage.persistErr}
	}
	return res, id, err
}

// Only an identifiable file redirect is a capability mismatch. Unknown,
// login and rate-limit redirects remain terminal, and none are followed.
func relayRedirect(res *http.Response, original *http.Request) bool {
	if res.StatusCode < http.StatusMultipleChoices || res.StatusCode >= http.StatusBadRequest || res.Header.Get(headerRetryAfter) != emptyString {
		return false
	}
	target, err := res.Location()
	if err != nil || target.Scheme != httpsScheme || target.User != nil {
		return false
	}
	return target.String() == original.URL.String() || target.Host == releaseAssetsHost || target.Host == objectsHost
}
