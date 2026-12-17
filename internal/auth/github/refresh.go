package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

// ErrRefreshNotSent means the proactive refresh failed before sending
// credentials. A response rejecting an API request never qualifies.
var ErrRefreshNotSent = fmt.Errorf(errMsgRefreshNotSent, network.ErrNotSent)

type refreshCall struct {
	done              chan struct{}
	err               error
	afterUnauthorized bool
}

// Bind cancels account-owned work when its generation ends. The caller
// must also check generation before accepting results from a canceled job.
func (s *Service) Bind(ctx context.Context, generation uint64) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed || generation != s.generation || s.pair.Access == emptyString {
		cancel()
	}
	stop := context.AfterFunc(s.life, cancel)
	s.mu.Unlock()
	return ctx, func() { stop(); cancel() }
}

func (s *Service) Get(ctx context.Context, generation uint64, endpoint string) (*http.Response, error) {
	ctx, cancel := s.Bind(ctx, generation)
	defer cancel()
	var rejected string
	for attempt := firstIndex; attempt < maxRefreshAttempts; attempt++ {
		p, err := s.usable(ctx, generation, rejected)
		if err != nil {
			if rejected != emptyString && errors.Is(err, ErrRefreshNotSent) {
				return nil, network.ErrNotSent
			}
			return nil, err
		}
		res, err := s.net.API(ctx, p.AccountID, endpoint, p.Access)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil || s.Snapshot().Generation != generation {
			res.Body.Close()
			return nil, ErrChanged
		}
		if res.StatusCode != http.StatusUnauthorized {
			return res, nil
		}
		res.Body.Close()
		rejected = p.Access
	}
	s.writer <- struct{}{}
	defer func() { <-s.writer }()
	s.mu.Lock()
	if generation == s.generation && s.pair.Access == rejected {
		s.ref.Invalid = true
		ref := s.ref
		s.invalidateLocked()
		s.mu.Unlock()
		if ref.Key != emptyString {
			save, stop := context.WithTimeout(context.Background(), saveSeconds*time.Second)
			defer stop()
			if s.db.Put(save, settingsKey, ref) != nil {
				return nil, ErrStorage
			}
		}
	} else {
		s.mu.Unlock()
	}
	return nil, ErrReconnect
}

func (s *Service) invalidateLocked() {
	if s.ref.ID == unsetID {
		s.ref = pointer{ID: s.pair.AccountID, Login: s.pair.Login, Invalid: true, Client: s.cfg.ID}
	}
	s.resetLocked()
	s.status = ReauthRequired
}

func (s *Service) usable(ctx context.Context, gen uint64, rejected string) (Pair, error) {
	for {
		if err := ctx.Err(); err != nil {
			return Pair{}, err
		}
		s.mu.Lock()
		p := s.pair
		if gen != s.generation || s.closed || p.Access == emptyString {
			s.mu.Unlock()
			return Pair{}, ErrChanged
		}
		f := s.flight
		if f == nil {
			if p.Access != rejected && time.Until(p.ExpiresAt) > refreshAheadMinutes*time.Minute {
				s.mu.Unlock()
				return p, nil
			}
			if s.loginCancel != nil || s.candidate.Access != emptyString {
				s.mu.Unlock()
				return Pair{}, ErrActive
			}
			if time.Now().Before(s.cooldown) {
				err := s.cooldownCause
				s.mu.Unlock()
				return Pair{}, err
			}
			f = &refreshCall{done: make(chan struct{}), afterUnauthorized: rejected != emptyString}
			s.flight = f
			s.status = Refreshing
			s.workers.Add(singleWorker)
			go s.refresh(s.life, gen, p, s.ref, f)
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return Pair{}, ctx.Err()
		case <-f.done:
			if f.err != nil {
				return Pair{}, f.err
			}
		}
	}
}

func (s *Service) refresh(life context.Context, gen uint64, p Pair, ref pointer, f *refreshCall) {
	defer s.workers.Done()
	ctx, cancel := context.WithTimeout(life, refreshSeconds*time.Second)
	defer cancel()
	next, updated, err := s.rotate(ctx, p, ref)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(f.done)
	if gen != s.generation || s.closed {
		f.err = ErrChanged
		return
	}
	s.flight = nil
	s.ref = updated
	f.err = err
	switch {
	case err == nil:
		s.pair = next
		s.status = s.idle()
		return
	case errors.Is(err, ErrStorage):
		if next.Access != emptyString {
			// The previous pair is unusable. Only a user choice can resume.
			s.resetLocked()
			s.candidate = next
		}
		s.status = StorageError
	case errors.Is(err, network.ErrNotSent), errors.Is(err, network.ErrBudget):
		if !f.afterUnauthorized && errors.Is(err, network.ErrNotSent) {
			f.err = ErrRefreshNotSent
		}
		s.status = s.idle()
	default:
		s.invalidateLocked()
		f.err = ErrReconnect
		return
	}
	s.cooldown = time.Now().Add(time.Minute)
	s.cooldownCause = f.err
}

// Mark the old record unusable on disk before the irreversible remote
// rotation. A crash or a lost response must not replay the old refresh.
func (s *Service) rotate(ctx context.Context, p Pair, ref pointer) (Pair, pointer, error) {
	held := ref
	if ref.Key != emptyString {
		held.Invalid = true
		s.writer <- struct{}{}
		deferUnlock := func() { <-s.writer }
		if ctx.Err() != nil || s.db.Put(ctx, settingsKey, held) != nil {
			deferUnlock()
			return Pair{}, ref, ErrStorage
		}
		deferUnlock()
	}
	next, err := s.cfg.Rotate(ctx, s.net, p)
	if ref.Key == emptyString {
		return next, ref, err
	}
	s.writer <- struct{}{}
	defer func() { <-s.writer }()
	if ctx.Err() != nil {
		return Pair{}, held, ErrReconnect
	}
	if err != nil {
		if errors.Is(err, network.ErrBudget) || errors.Is(err, network.ErrNotSent) {
			if s.db.Put(ctx, settingsKey, ref) != nil {
				return Pair{}, held, ErrReconnect
			}
			return Pair{}, ref, err
		}
		return Pair{}, held, err
	}
	ref.Login = next.Login
	if s.vault.save(ref.Key, next) != nil || s.db.Put(ctx, settingsKey, ref) != nil {
		return next, held, ErrStorage
	}
	return next, ref, nil
}

const (
	errMsgRefreshNotSent = "proactive refresh: %w"
	maxRefreshAttempts   = 2
	refreshAheadMinutes  = 2
	refreshSeconds       = 35
	saveSeconds          = 5
)
