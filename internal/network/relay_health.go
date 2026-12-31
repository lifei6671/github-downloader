package network

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type RelayOutcome uint8

const (
	RelayNeutral RelayOutcome = iota
	RelayVerified
	RelayInterrupted
	RelayBadRange
	RelayBadLength
	RelayDigestMismatch
	RelayErrorPage
	relayUnsupported
)

const (
	failureThreshold    = 3
	capabilityThreshold = 2
	maxBackoff          = 8 * time.Minute
)

type relayConflict struct {
	ID                 string
	Revision, Sequence int64
}

func (src RelaySource) identity() string {
	if src.Endpoint.Host == emptyString {
		return httpsPrefix + src.Host + slash + string(RelayURL) + queryStart
	}
	return src.Endpoint.Base() + string(src.Endpoint.Format) + queryStart + src.Endpoint.Query
}

func (state *relayState) conflict() (relayConflict, bool) {
	b := state.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	conflict, ok := b.isolation[state.status.identity()]
	return conflict, ok
}

func (state *relayState) isolated() bool {
	conflict, blocked := state.conflict()
	if !blocked {
		return false
	}
	c := state.choice
	return !IsExtensionRelay(c.ID) || c.Sequence <= conflict.Sequence || c.ID == conflict.ID || !slices.Contains(strings.Split(c.CorrectionFor, comma), conflict.ID)
}

type relayCircuit struct {
	lastTask string
	failures int
	until    time.Time
	delay    time.Duration
}

func (c *relayCircuit) fail(now time.Time, task string, threshold int) {
	if threshold == capabilityThreshold && task != emptyString && task == c.lastTask && c.until.IsZero() {
		return
	}
	c.lastTask = task
	c.failures++
	if c.failures >= threshold {
		c.delay = min(maxBackoff, max(time.Minute, c.delay+c.delay))
		c.until = now.Add(c.delay)
	}
}

type relayHealth struct {
	rotation                                                           relayRotation
	next, settled                                                      uint64
	trial                                                              *relayAttempt
	connection, form, byteRange, wholeLength, partialLength, errorPage relayCircuit
	samples                                                            []relaySample
}

func (h *relayHealth) circuits(resume bool) []*relayCircuit {
	if resume {
		return []*relayCircuit{&h.connection, &h.form, &h.byteRange, &h.partialLength, &h.errorPage}
	}
	return []*relayCircuit{&h.connection, &h.form, &h.wholeLength, &h.errorPage}
}
func (h *relayHealth) probeable() bool {
	return h.trial == nil && !h.testing(false) && !h.testing(true)
}
func (h *relayHealth) testing(resume bool) bool {
	return slices.ContainsFunc(h.circuits(resume), func(c *relayCircuit) bool { return !c.until.IsZero() })
}
func (h *relayHealth) allowed(resume bool, now time.Time) bool {
	return h.trial == nil && !slices.ContainsFunc(h.circuits(resume), func(c *relayCircuit) bool { return now.Before(c.until) })
}

type relayAttempt struct {
	sent         atomic.Bool
	once         sync.Once
	service      *Service
	state        *relayState
	choice       RelayChoice
	src          RelaySource
	task         string
	exit, number uint64
	resume       bool
	correction   bool
	sample       relaySample
}

// The transport owns HTTP slots. A separate attempt survives Body.Close
// until the writer has verified the whole file.
func (s *Service) startAttempt(stage *relayStage, src RelaySource, state *relayState, exit uint64) (*relayAttempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.relayAllowedLocked(state, false) || !state.fits(stage.policy.Size) || !state.health.allowed(stage.resume, time.Now()) || exit != s.exitVersion {
		return nil, errNoAvailableRelay
	}
	_, correction := state.conflict()
	if correction && stage.resume {
		return nil, errNoAvailableRelay
	}
	h := &state.health
	h.next++
	attempt := &relayAttempt{service: s, state: state, src: src, choice: state.choice, exit: exit, number: h.next, task: stage.policy.TaskID, resume: stage.resume, correction: correction}
	attempt.sample = relaySample{at: time.Now(), class: sampleClass(stage.policy.Size, stage.policy.Offset), resume: stage.resume}
	if correction {
		b := s.budget
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.correctionTrial == nil {
			b.correctionTrial = make(map[string]*relayAttempt)
		}
		key := src.identity()
		if b.correctionTrial[key] != nil {
			return nil, errNoAvailableRelay
		}
		b.correctionTrial[key] = attempt
	}
	if correction || h.testing(stage.resume) {
		h.trial = attempt
	}
	return attempt, nil
}

func (a *relayAttempt) finish(outcome RelayOutcome) {
	if a == nil {
		return
	}
	a.once.Do(func() {
		s := a.service
		s.mu.Lock()
		defer s.mu.Unlock()
		state := a.state
		current := a.exit == s.exitVersion && s.relays[a.src.ID] == state
		if a.correction {
			b := s.budget
			b.mu.Lock()
			key := a.src.identity()
			if b.correctionTrial[key] == a {
				delete(b.correctionTrial, key)
			}
			b.mu.Unlock()
		}
		if outcome == RelayDigestMismatch {
			s.isolateLocked(a.origin())
		}
		if !current {
			return
		}
		h := &state.health
		trial := h.trial == a
		if trial {
			h.trial = nil
			s.wakeRelaysLocked()
		}
		if outcome == RelayNeutral {
			return
		}
		now := time.Now()
		if IsBuiltinRelay(a.src.ID) {
			h.observe(a.sample, outcome, now)
		}
		if a.number <= h.settled || !trial && (h.trial != nil || h.testing(a.resume)) {
			return
		}
		h.settled = a.number
		switch outcome {
		case RelayVerified:
			if !s.relayEnabled || state.disabled || state.isolated() {
				return
			}
			if trial && a.correction {
				b := s.budget
				b.mu.Lock()
				if old, ok := b.isolation[a.src.identity()]; ok && old.Sequence < a.choice.Sequence && slices.Contains(strings.Split(a.choice.CorrectionFor, comma), old.ID) {
					delete(b.isolation, a.src.identity())
					b.markChanged()
				}
				b.mu.Unlock()
			}
			for _, c := range h.circuits(a.resume) {
				*c = relayCircuit{}
			}
			state.status.CoolingUntil = time.Time{}
			if IsBuiltinRelay(a.src.ID) {
				s.relayPreferred = a.src.ID
			}
		case RelayInterrupted:
			h.connection.fail(now, a.task, failureThreshold)
			state.status.Error = codeBodyFailed
			state.status.RangeReadable = false
			state.status.CoolingUntil = now.Add(time.Minute)
		case RelayBadRange:
			h.byteRange.fail(now, a.task, capabilityThreshold)
		case RelayBadLength:
			if a.resume {
				h.partialLength.fail(now, a.task, capabilityThreshold)
			} else {
				h.wholeLength.fail(now, a.task, capabilityThreshold)
			}
		case RelayErrorPage:
			h.errorPage.fail(now, a.task, capabilityThreshold)
		case relayUnsupported:
			h.form.fail(now, a.task, capabilityThreshold)
		}
	})
}

// RelayOrigin is saved with the bytes that identify this endpoint. Do
// not infer an extension's original definition from the current catalog.
type RelayOrigin struct {
	ID                 string
	Endpoint           RelayEndpoint
	Revision, Sequence int64
}

func (a *relayAttempt) origin() RelayOrigin {
	return RelayOrigin{ID: a.src.ID, Endpoint: a.src.Endpoint, Revision: a.choice.Revision, Sequence: a.choice.Sequence}
}

func AssetOrigin(res *http.Response) RelayOrigin {
	if body, ok := res.Body.(*assetBody); ok {
		return body.attempt.origin()
	}
	return RelayOrigin{}
}

// RejectRelayPrefix handles a complete checkpoint recovered before verification.
// Legacy fixed IDs uniquely determine their endpoint. Legacy custom and
// extension IDs without the original definition are insufficient evidence.
func (s *Service) RejectRelayPrefix(prefix string, origin RelayOrigin) {
	id := RouteRelayID(prefix)
	if origin == (RelayOrigin{}) && RelayName(id) != emptyString {
		origin.ID = id
	}
	if !IsRelay(id) || origin.ID != id || (IsCustomRelay(id) || IsExtensionRelay(id)) && !origin.Endpoint.valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isolateLocked(origin)
}

func (s *Service) isolateLocked(origin RelayOrigin) {
	src := (RelayChoice{ID: origin.ID, Endpoint: origin.Endpoint, Group: origin.Endpoint.Host}).Source()
	if src.Host == emptyString {
		return
	}
	key := src.identity()
	b := s.budget
	b.mu.Lock()
	if b.isolation[key].Sequence <= origin.Sequence {
		b.isolation[key] = relayConflict{ID: origin.ID, Sequence: origin.Sequence, Revision: origin.Revision}
		b.markChanged()
	}
	b.mu.Unlock()
	if s.relayPreferred == origin.ID {
		s.relayPreferred = emptyString
	}
	s.revokeRelaysLocked()
}

type assetBody struct {
	*cancelBody
	attempt *relayAttempt
}

func (body *assetBody) Read(p []byte) (int, error) {
	start := time.Now()
	n, err := body.cancelBody.Read(p)
	sample := &body.attempt.sample
	sample.readTime += time.Since(start)
	if n > emptyCount && sample.bytes == emptyCount {
		sample.first = time.Since(sample.at)
	}
	sample.bytes += int64(n)
	return n, err
}
func AssetLimited(res *http.Response) {
	if body, ok := res.Body.(*assetBody); ok {
		body.attempt.sample.limited = true
	}
}
func FinishAsset(res *http.Response, outcome RelayOutcome) {
	if body, ok := res.Body.(*assetBody); ok {
		body.attempt.finish(outcome)
	}
}
